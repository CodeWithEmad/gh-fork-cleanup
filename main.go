package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	cliBrowser "github.com/cli/browser"
	"github.com/cli/go-gh/v2"
	"github.com/cli/go-gh/v2/pkg/browser"
	"github.com/cli/go-gh/v2/pkg/term"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

// ghExec runs the gh CLI and openURL opens a web page. Tests replace them with fakes.
var (
	ghExec  = gh.ExecContext
	openURL = func(url string) error {
		// Browsers log to the terminal. A nil writer discards that output
		// without waiting for the browser to exit.
		cliBrowser.Stdout, cliBrowser.Stderr = nil, nil
		return browser.New("", nil, nil).Browse(url)
	}
)

// ghJSON runs gh and decodes its JSON output into v.
func ghJSON(ctx context.Context, v any, args ...string) error {
	stdout, stderr, err := ghExec(ctx, args...)
	if err != nil {
		return fmt.Errorf("%w\nOutput: %s", err, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), v); err != nil {
		return fmt.Errorf("parsing gh response: %w", err)
	}
	return nil
}

// isTerminal reports whether output goes to a terminal. Tests replace it.
var isTerminal = func() bool { return term.FromEnv().IsTerminalOutput() }

// startSpinner shows label with an animation until the returned function is
// called, which then erases the line. It is safe to call that function more than
// once. Nothing is shown when the output is not a terminal.
func startSpinner(ctx context.Context, label string) (stop func()) {
	if !isTerminal() {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	draw := func(i int) { fmt.Printf("\r%s %s...", frames[i%len(frames)], label) }
	draw(0)

	go func() {
		defer close(stopped)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		for i := 1; ; i++ {
			select {
			case <-ctx.Done():
				// Blank the frame, the space, the label and the dots
				fmt.Printf("\r%s\r", strings.Repeat(" ", len([]rune(label))+5))
				return
			case <-ticker.C:
				draw(i)
			}
		}
	}()

	return func() {
		cancel()
		<-stopped
	}
}

// withSpinner runs fetch while showing a spinner.
func withSpinner[T any](ctx context.Context, label string, fetch func(context.Context) (T, error)) (T, error) {
	defer startSpinner(ctx, label)()
	return fetch(ctx)
}

// viewerNodes runs a paginated query on the given connection of the viewer and
// returns the nodes of all its pages. The query must accept an $after cursor.
func viewerNodes[T any](ctx context.Context, query, field string) ([]T, error) {
	var nodes []T
	var cursor string

	for {
		args := []string{"api", "graphql", "-f", "query=" + query}
		if cursor != "" {
			args = append(args, "-f", "after="+cursor)
		}

		var resp struct {
			Data struct {
				Viewer map[string]struct {
					Nodes    []T `json:"nodes"`
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
				} `json:"viewer"`
			} `json:"data"`
		}
		if err := ghJSON(ctx, &resp, args...); err != nil {
			return nil, err
		}

		page := resp.Data.Viewer[field]
		nodes = append(nodes, page.Nodes...)

		if !page.PageInfo.HasNextPage {
			return nodes, nil
		}
		cursor = page.PageInfo.EndCursor
	}
}

// getPullRequests returns the pull requests of the viewer, newest first, by the
// repository holding their branch.
func getPullRequests(ctx context.Context) (map[string][]PullRequestInfo, error) {
	// GraphQL query to get all PRs with pagination
	query := `
		query($after: String) {
			viewer {
				pullRequests(first: 100, after: $after, orderBy: {field: CREATED_AT, direction: DESC}) {
					nodes {
						headRepository {
							nameWithOwner
						}
						number
						state
						title
						url
					}
					pageInfo {
						hasNextPage
						endCursor
					}
				}
			}
		}
	`

	prs, err := viewerNodes[PullRequestInfo](ctx, query, "pullRequests")
	if err != nil {
		return nil, fmt.Errorf("error fetching pull requests: %w", err)
	}

	// Map repositories to their PRs
	reposWithPRs := make(map[string][]PullRequestInfo)
	for _, pr := range prs {
		if name := pr.HeadRepository.NameWithOwner; name != "" {
			reposWithPRs[name] = append(reposWithPRs[name], pr)
		}
	}

	return reposWithPRs, nil
}

func getForks(ctx context.Context) ([]Repo, error) {
	// GraphQL query to get all forks with pagination
	query := `
		query($after: String) {
			viewer {
				repositories(first: 100, after: $after, isFork: true, orderBy: {field: UPDATED_AT, direction: DESC}) {
					nodes {
						nameWithOwner
						updatedAt
						pushedAt
						isArchived
						viewerPermission
						owner {
							login
						}
						parent {
							nameWithOwner
							defaultBranchRef {
								name
							}
						}
						defaultBranchRef {
							name
						}
					}
					pageInfo {
						hasNextPage
						endCursor
					}
				}
			}
		}
	`

	repos, err := viewerNodes[Repo](ctx, query, "repositories")
	if err != nil {
		return nil, fmt.Errorf("error fetching forks: %w", err)
	}

	// GitHub also lists repositories where the viewer is only a collaborator;
	// those are not theirs to delete.
	return slices.DeleteFunc(repos, func(repo Repo) bool {
		return repo.ViewerPermission != "ADMIN"
	}), nil
}

func getCommitComparison(ctx context.Context, fork Repo) (*CommitComparison, error) {
	if fork.Parent.NameWithOwner == "" || fork.Parent.DefaultBranchRef.Name == "" || fork.DefaultBranchRef.Name == "" {
		return nil, fmt.Errorf("missing required repository information")
	}

	return compareWithParent(ctx, fork, fork.Parent.DefaultBranchRef.Name, fork.DefaultBranchRef.Name)
}

// compareWithParent compares a branch of the fork against a branch of its parent.
func compareWithParent(ctx context.Context, fork Repo, base, head string) (*CommitComparison, error) {
	// With the same owner on both sides, "owner:branch" names the parent's own
	// branch and would always report nothing ahead.
	if owner, _, _ := strings.Cut(fork.Parent.NameWithOwner, "/"); strings.EqualFold(owner, fork.Owner.Login) {
		return nil, errors.New("cannot compare a fork with a parent owned by the same account")
	}

	var comparison CommitComparison
	if err := ghJSON(ctx, &comparison, "api", fmt.Sprintf("repos/%s/compare/%s...%s:%s",
		fork.Parent.NameWithOwner,
		escapeBranch(base),
		fork.Owner.Login,
		escapeBranch(head),
	)); err != nil {
		return nil, fmt.Errorf("error comparing repositories: %w", err)
	}

	return &comparison, nil
}

// escapeBranch escapes a branch name for use in a URL path, keeping slashes.
func escapeBranch(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// getBranches returns the head commit of every branch of repo, by branch name.
func getBranches(ctx context.Context, repo string) (map[string]string, error) {
	stdout, stderr, err := ghExec(ctx, "api", "--paginate", "repos/"+repo+"/branches?per_page=100",
		"--jq", `.[] | "\(.name) \(.commit.sha)"`)
	if err != nil {
		return nil, fmt.Errorf("error listing branches of %s: %w\nOutput: %s", repo, err, stderr.String())
	}

	branches := make(map[string]string)
	for line := range strings.Lines(stdout.String()) {
		if name, sha, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			branches[name] = sha
		}
	}
	return branches, nil
}

// unpushedBranches describes the branches of fork, not only the default one,
// that have commits the parent does not have.
func unpushedBranches(ctx context.Context, fork Repo) ([]string, error) {
	if fork.Parent.NameWithOwner == "" {
		return nil, errors.New("parent repository is not available")
	}
	branches, err := getBranches(ctx, fork.NameWithOwner)
	if err != nil {
		return nil, err
	}
	parentBranches, err := getBranches(ctx, fork.Parent.NameWithOwner)
	if err != nil {
		return nil, err
	}

	// A branch pointing at the head of any parent branch has nothing of its own
	inParent := make(map[string]bool, len(parentBranches))
	for _, sha := range parentBranches {
		inParent[sha] = true
	}

	var unpushed []string
	for _, name := range slices.Sorted(maps.Keys(branches)) {
		if inParent[branches[name]] {
			continue
		}
		base := fork.Parent.DefaultBranchRef.Name
		if _, ok := parentBranches[name]; ok {
			base = name
		}
		comparison, err := compareWithParent(ctx, fork, base, name)
		if err != nil {
			return nil, fmt.Errorf("branch %s: %w", name, err)
		}
		if comparison.AheadBy > 0 {
			unpushed = append(unpushed, fmt.Sprintf("branch %s is %d commit(s) ahead", name, comparison.AheadBy))
		}
	}
	return unpushed, nil
}

// reasonsToKeep lists what could be lost by deleting fork.
func reasonsToKeep(ctx context.Context, fork Repo, openPRs []PullRequestInfo) []string {
	var reasons []string
	if len(openPRs) > 0 {
		reasons = append(reasons, fmt.Sprintf("%d open pull request(s)", len(openPRs)))
	}
	unpushed, err := unpushedBranches(ctx, fork)
	if err != nil {
		return append(reasons, fmt.Sprintf("could not check for unpushed commits: %v", err))
	}
	return append(reasons, unpushed...)
}

// sortOrders are the values accepted by --sort.
var sortOrders = []string{"updated", "pushed", "prs", "random"}

// sortForks orders forks by one of sortOrders. They arrive most recently
// updated first, which is also how ties are ordered.
func sortForks(forks []Repo, prs map[string][]PullRequestInfo, order string) {
	openPRs := func(fork Repo) int {
		open, _, _ := splitByState(prs[fork.NameWithOwner])
		return len(open)
	}

	switch order {
	case "pushed": // most recently pushed first
		slices.SortStableFunc(forks, func(a, b Repo) int { return strings.Compare(b.PushedAt, a.PushedAt) })
	case "prs": // most open pull requests first
		slices.SortStableFunc(forks, func(a, b Repo) int { return cmp.Compare(openPRs(b), openPRs(a)) })
	case "random":
		rand.Shuffle(len(forks), func(i, j int) { forks[i], forks[j] = forks[j], forks[i] })
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gh fork-cleanup",
		Short: "Clean up your GitHub forks",
		Long: `A CLI tool to help you clean up your GitHub forks.
It shows you all your forks, highlighting those that haven't been updated recently
and asks before deleting each one, with an extra confirmation when you could lose work.`,
		Args:          cobra.NoArgs,
		RunE:          cleanupForks,
		SilenceUsage:  true, // Don't show usage on error
		SilenceErrors: true, // Disable cobra error handling. Errors are handled in the main function, we skip some of them
	}
	cmd.Flags().BoolP("skip-confirmation", "s", false, "Skip the extra confirmation for forks with open pull requests or unpushed commits")
	cmd.Flags().BoolP("force", "f", false, "Delete all forks without open pull requests or unpushed commits, after one confirmation")
	cmd.Flags().BoolP("help", "h", false, "Show help for the fork-cleanup extension")
	cmd.Flags().String("sort", "updated", "Order of forks: "+strings.Join(sortOrders, ", "))
	cmd.Flags().BoolP("reverse", "r", false, "Reverse the order of forks")
	cmd.MarkFlagsMutuallyExclusive("force", "skip-confirmation")
	return cmd
}

func cleanupForks(cmd *cobra.Command, _ []string) error {
	// retrieve the context set in the main function
	ctx := cmd.Context()

	// Get flags
	force, err := cmd.Flags().GetBool("force")
	if err != nil {
		return err
	}
	skipConfirmation, err := cmd.Flags().GetBool("skip-confirmation")
	if err != nil {
		return err
	}
	order, err := cmd.Flags().GetString("sort")
	if err != nil {
		return err
	}
	if !slices.Contains(sortOrders, order) {
		return fmt.Errorf("unknown sort order %q, use one of: %s", order, strings.Join(sortOrders, ", "))
	}
	reverse, err := cmd.Flags().GetBool("reverse")
	if err != nil {
		return err
	}

	reposWithPRs, err := withSpinner(ctx, "Fetching your pull requests", getPullRequests)
	if err != nil {
		return err
	}
	forks, err := withSpinner(ctx, "Fetching your forks", getForks)
	if err != nil {
		return err
	}

	if len(forks) == 0 {
		fmt.Println("No forked repositories found.")
		return nil
	}

	color.New(color.FgCyan, color.Bold).Printf("📦 Found %d forks\n", len(forks))
	sortForks(forks, reposWithPRs, order)
	if reverse {
		slices.Reverse(forks)
	}

	color.New(color.FgYellow).Println("⚠️  Deletion is permanent and checks can miss things. Use at your own risk.")

	input := newScanner(cmd.InOrStdin())
	var safeToDelete []string // collected with --force, deleted after confirmation
	var deleted, failed, notReviewed int
	for i, fork := range forks {
		if err := ctx.Err(); err != nil {
			return err
		}
		open, closed, merged := splitByState(reposWithPRs[fork.NameWithOwner])
		printFork(ctx, fmt.Sprintf("%d/%d", i+1, len(forks)), fork, open, closed, merged)

		if force {
			if reasons := reasonsToKeep(ctx, fork, open); len(reasons) > 0 {
				printReasons(reasons)
				color.New(color.FgBlue).Printf("🛡️  Keeping %s\n", fork.NameWithOwner)
			} else {
				safeToDelete = append(safeToDelete, fork.NameWithOwner)
			}
			continue
		}

		confirmed, err := confirmDelete(ctx, input, fork, open, skipConfirmation)
		if errors.Is(err, errQuit) {
			notReviewed = len(forks) - i
			break
		}
		if err != nil {
			return fmt.Errorf("error reading input: %w", err)
		}
		if !confirmed {
			color.New(color.FgBlue).Printf("⏭️  Skipping %s...\n", fork.NameWithOwner)
			continue
		}
		if deleteRepo(ctx, fork.NameWithOwner) {
			deleted++
		} else {
			failed++
		}
	}

	if force {
		if deleted, failed, err = deleteAll(ctx, input, safeToDelete); err != nil {
			return err
		}
	}
	// Ctrl+C during the last deletion must not look like success
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Println()
	summary := fmt.Sprintf("Deleted %d, skipped %d", deleted, len(forks)-deleted-failed-notReviewed)
	if failed > 0 {
		summary += fmt.Sprintf(", failed %d", failed)
	}
	if notReviewed > 0 {
		summary += fmt.Sprintf(", not reviewed %d", notReviewed)
	}
	color.New(color.FgCyan, color.Bold).Printf("✨ Process complete! %s.\n", summary)

	return nil
}

// deleteAll lists repos and deletes them once the user types how many there are.
// It returns how many were deleted and how many failed.
func deleteAll(ctx context.Context, input *scanner, repos []string) (deleted, failed int, err error) {
	fmt.Println()
	if len(repos) == 0 {
		fmt.Println("No fork can be deleted without risk of losing work.")
		return 0, 0, nil
	}

	red := color.New(color.FgRed, color.Bold)
	red.Printf("You are about to delete %d repositories:\n", len(repos))
	for _, repo := range repos {
		fmt.Printf("   %s\n", repo)
	}

	answer, err := ask(ctx, input, red, fmt.Sprintf("❗ Type %d to delete them, anything else cancels: ", len(repos)))
	if err != nil {
		return 0, 0, fmt.Errorf("error reading input: %w", err)
	}
	if answer != strconv.Itoa(len(repos)) {
		color.New(color.FgBlue).Println("Cancelled. Nothing was deleted.")
		return 0, 0, nil
	}

	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return deleted, failed, err
		}
		if deleteRepo(ctx, repo) {
			deleted++
		} else {
			failed++
		}
	}
	return deleted, failed, nil
}

// printReasons shows what could be lost by deleting a fork.
func printReasons(reasons []string) {
	for _, reason := range reasons {
		color.New(color.FgRed).Printf("   ⚠️  %s\n", reason)
	}
}

// printFork shows what the user needs to know before deciding about a fork.
func printFork(ctx context.Context, position string, fork Repo, open, closed, merged []PullRequestInfo) {
	fmt.Print("\n")
	color.New(color.FgGreen, color.Bold).Printf("📂 Repository (%s): %s\n", position, fork.NameWithOwner)
	color.New(color.FgBlue).Printf("   🔄 Forked from: %s\n", fork.Parent.NameWithOwner)
	if fork.IsArchived {
		color.New(color.FgRed).Println("   📦 This repository is archived")
	}

	// Show commit comparison information
	comparison, err := getCommitComparison(ctx, fork)
	switch {
	case err != nil:
		color.New(color.FgRed).Println("   ❓ Could not compare commits with the parent repository")
	case comparison.AheadBy > 0:
		color.New(color.FgRed, color.Bold).Printf("   ⚠️  Commits: %d ahead, %d behind. Commits ahead are not in the parent!\n",
			comparison.AheadBy,
			comparison.BehindBy,
		)
	case comparison.BehindBy > 0:
		color.New(color.FgBlue).Printf("   📊 Commits: 0 ahead, %d behind\n", comparison.BehindBy)
	}

	// Show PR information upfront
	if len(open) > 0 {
		color.New(color.FgRed).Printf("   ⚠️ Has %d open pull request(s):\n", len(open))
		printPRs(open)
	}
	if len(closed) > 0 {
		color.New(color.FgRed).Printf("   🚫 %d pull request(s) closed without merging:\n", len(closed))
		printPRs(closed)
	}
	if len(merged) > 0 {
		color.New(color.FgGreen).Printf("   🟣 %d merged pull request(s):\n", len(merged))
		printPRs(merged)
	}
	color.New(color.FgYellow).Printf("   📅 Last updated: %s\n", fork.UpdatedAt)
}

// splitByState groups pull requests by state. Unknown states count as open.
func splitByState(prs []PullRequestInfo) (open, closed, merged []PullRequestInfo) {
	for _, pr := range prs {
		switch pr.State {
		case "CLOSED":
			closed = append(closed, pr)
		case "MERGED":
			merged = append(merged, pr)
		default:
			open = append(open, pr)
		}
	}
	return open, closed, merged
}

// printPRs lists the newest pull requests of prs.
func printPRs(prs []PullRequestInfo) {
	const limit = 5
	for _, pr := range prs[:min(len(prs), limit)] {
		color.New(color.FgYellow).Printf("      #%d: %s\n", pr.Number, pr.Title)
		color.New(color.FgBlue).Printf("      URL: %s\n", pr.URL)
	}
	if hidden := len(prs) - limit; hidden > 0 {
		fmt.Printf("      ...and %d more\n", hidden)
	}
}

// ask prints a prompt and returns the answer, trimmed and lowercased.
func ask(ctx context.Context, input *scanner, style *color.Color, prompt string) (string, error) {
	style.Print(prompt)
	if err := input.Read(ctx); err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(input.Text())), nil
}

// errQuit means the user asked to stop reviewing forks.
var errQuit = errors.New("quit")

// confirmDelete asks whether to delete fork. Anything but an explicit
// confirmation means no. If something could be lost, the user must also type
// "yes", unless skipConfirmation is set. Answering "q" returns errQuit.
func confirmDelete(ctx context.Context, input *scanner, fork Repo, openPRs []PullRequestInfo, skipConfirmation bool) (bool, error) {
	repo := fork.NameWithOwner
	magenta := color.New(color.FgMagenta)
	askOrQuit := func(style *color.Color, prompt string) (string, error) {
		answer, err := ask(ctx, input, style, prompt)
		if err == nil && answer == "q" {
			err = errQuit
		}
		return answer, err
	}

	answer, err := askOrQuit(magenta, "❔ Delete this repository? (y/n/o to open in browser/q to quit, default n): ")
	if err != nil {
		return false, err
	}

	if answer == "o" {
		if err := openURL("https://github.com/" + repo); err != nil {
			// this is a non-fatal error, just print a message
			// no need to stop the program
			fmt.Fprintf(os.Stderr, "Error opening URL: %v\n", err)
		}
		// Ask again after opening the URL
		answer, err = askOrQuit(magenta, "❔ Delete this repository? (y/n/q to quit, default n): ")
		if err != nil {
			return false, err
		}
	}

	if answer != "y" {
		return false, nil
	}
	if skipConfirmation {
		return true, nil
	}

	color.New(color.FgBlue).Println("🔍 Checking all branches...")
	reasons := reasonsToKeep(ctx, fork, openPRs)
	if len(reasons) == 0 {
		return true, nil
	}
	printReasons(reasons)

	answer, err = askOrQuit(color.New(color.FgRed, color.Bold),
		"❗ You may lose work. Are you ABSOLUTELY sure you want to delete it? (yes/N, q to quit): ")
	return answer == "yes", err
}

// deleteRepo deletes a repository and reports whether it worked. A failure is
// printed and does not stop the run.
func deleteRepo(ctx context.Context, repo string) bool {
	color.New(color.FgRed).Printf("🗑️  Deleting %s...\n", repo)
	_, stderr, err := ghExec(ctx, "repo", "delete", repo, "--yes")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error deleting %s: %v %s\n", repo, err, stderr.String())
		return false
	}
	color.New(color.FgGreen).Printf("✅ Successfully deleted %s.\n", repo)
	return true
}

// run executes the root command and handles context cancellation.
//
// It returns an exit code based on the command execution result.
// If the command is canceled (e.g., by Ctrl+C), it returns 130.
// If an error occurs, it prints the error to stderr and returns 1.
// Otherwise, it returns 0 for a successful execution.
func run(ctx context.Context) int {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt)
	defer cancel()

	// These make gh color its JSON output, which then cannot be parsed
	os.Unsetenv("CLICOLOR_FORCE")
	os.Unsetenv("GH_FORCE_TTY")

	err := newRootCmd().ExecuteContext(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			// handle the CTRL+C case silently
			return 130 // classic exit code for a SIGINT (Ctrl+C) termination
		}

		fmt.Fprintln(os.Stderr, err)
		return 1 // return a non-zero exit code for any other error
	}

	return 0 // success
}

func main() {
	os.Exit(run(context.Background()))
}
