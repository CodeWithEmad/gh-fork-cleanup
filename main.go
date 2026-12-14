package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/cli/go-gh/v2"
	"github.com/cli/go-gh/v2/pkg/browser"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

// ghExec runs the gh CLI and openURL opens a web page. Tests replace them with fakes.
var (
	ghExec  = gh.ExecContext
	openURL = browser.New("", os.Stdout, os.Stderr).Browse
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

// startSpinner animates a spinner until the returned function is called.
// It is safe to call that function more than once.
func startSpinner(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})

	go func() {
		defer close(stopped)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		for i := 0; ; i++ {
			select {
			case <-ctx.Done():
				fmt.Print("\r") // Clear the spinner
				return
			case <-ticker.C:
				fmt.Printf("\r%s Fetching forks", frames[i%len(frames)])
			}
		}
	}()

	return func() {
		cancel()
		<-stopped
	}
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

func getReposWithOpenPRs(ctx context.Context) (map[string][]PullRequestInfo, error) {
	// GraphQL query to get all open PRs with pagination
	query := `
		query($after: String) {
			viewer {
				pullRequests(states: [OPEN], first: 100, after: $after) {
					nodes {
						headRepository {
							nameWithOwner
						}
						number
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
		return nil, fmt.Errorf("error fetching open PRs: %w", err)
	}

	// Map repositories to their open PRs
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

	// Use gh api to get the comparison between the fork and its parent
	var comparison CommitComparison
	if err := ghJSON(ctx, &comparison, "api", fmt.Sprintf("repos/%s/compare/%s...%s:%s",
		fork.Parent.NameWithOwner,
		fork.Parent.DefaultBranchRef.Name,
		fork.Owner.Login,
		fork.DefaultBranchRef.Name,
	)); err != nil {
		return nil, fmt.Errorf("error comparing repositories: %w", err)
	}

	return &comparison, nil
}

var rootCmd = &cobra.Command{
	Use:   "gh fork-cleanup",
	Short: "Clean up your GitHub forks",
	Long: `A CLI tool to help you clean up your GitHub forks.
It shows you all your forks, highlighting those that haven't been updated recently
and allows you to delete them if they don't have any open pull requests.`,
	RunE:          cleanupForks,
	SilenceUsage:  true, // Don't show usage on error
	SilenceErrors: true, // Disable cobra error handling. Errors are handled in the main function, we skip some of them
}

func init() {
	rootCmd.Flags().BoolP("skip-confirmation", "s", false, "Skip confirmation for forks with open pull requests")
	rootCmd.Flags().BoolP("force", "f", false, "It will automatically delete all forks. Be careful when using this option.")
	rootCmd.Flags().BoolP("help", "h", false, "Show help for the fork-cleanup extension")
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

	stopSpinner := startSpinner(ctx)
	defer stopSpinner()

	// Get all repos with open PRs
	color.New(color.FgBlue).Println("Fetching repositories with open pull requests...")
	reposWithPRs, err := getReposWithOpenPRs(ctx)
	if err != nil {
		return err
	}

	// Fetch all forks using GraphQL
	forks, err := getForks(ctx)
	if err != nil {
		return err
	}
	stopSpinner()

	if len(forks) == 0 {
		fmt.Println("No forked repositories found.")
		return nil
	}

	color.New(color.FgCyan, color.Bold).Printf("📦 Found %d forks\n", len(forks))
	input := newScanner(cmd.InOrStdin())
	for _, fork := range forks {
		prs := reposWithPRs[fork.NameWithOwner]
		printFork(ctx, fork, prs)

		if !force {
			// Forks with open PRs need a second confirmation unless it is skipped
			confirmed, err := confirmDelete(ctx, input, fork.NameWithOwner, len(prs) > 0 && !skipConfirmation)
			if err != nil {
				return fmt.Errorf("error reading input: %w", err)
			}
			if !confirmed {
				color.New(color.FgBlue).Printf("⏭️  Skipping %s...\n", fork.NameWithOwner)
				continue
			}
		}

		deleteRepo(ctx, fork.NameWithOwner)
	}
	fmt.Println()
	color.New(color.FgCyan, color.Bold).Println("✨ Process complete!")

	return nil
}

// printFork shows what the user needs to know before deciding about a fork.
func printFork(ctx context.Context, fork Repo, prs []PullRequestInfo) {
	fmt.Print("\n")
	color.New(color.FgGreen, color.Bold).Printf("📂 Repository: %s\n", fork.NameWithOwner)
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
	if len(prs) > 0 {
		color.New(color.FgRed).Printf("   ⚠️ Has %d open pull request(s):\n", len(prs))
		for _, pr := range prs {
			color.New(color.FgYellow).Printf("      #%d: %s\n", pr.Number, pr.Title)
			color.New(color.FgBlue).Printf("      URL: %s\n", pr.URL)
		}
	}
	color.New(color.FgYellow).Printf("   📅 Last updated: %s\n", fork.UpdatedAt)
}

// ask prints a prompt and returns the answer, trimmed and lowercased.
func ask(ctx context.Context, input *scanner, style *color.Color, prompt string) (string, error) {
	style.Print(prompt)
	if err := input.Read(ctx); err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(input.Text())), nil
}

// confirmDelete asks whether to delete repo. Anything but an explicit
// confirmation means no. With needsYes, the user must also type "yes".
func confirmDelete(ctx context.Context, input *scanner, repo string, needsYes bool) (bool, error) {
	magenta := color.New(color.FgMagenta)

	answer, err := ask(ctx, input, magenta, "❔ Delete this repository? (y/n/o to open in browser, default n): ")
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
		answer, err = ask(ctx, input, magenta, "❔ Delete this repository? (y/n, default n): ")
		if err != nil {
			return false, err
		}
	}

	if answer != "y" {
		return false, nil
	}
	if !needsYes {
		return true, nil
	}

	answer, err = ask(ctx, input, color.New(color.FgRed, color.Bold),
		"❗ This fork has open PRs. Are you ABSOLUTELY sure you want to delete it? (yes/N): ")
	return answer == "yes", err
}

// deleteRepo deletes a repository. A failure is reported and does not stop the run.
func deleteRepo(ctx context.Context, repo string) {
	color.New(color.FgRed).Printf("🗑️  Deleting %s...\n", repo)
	_, stderr, err := ghExec(ctx, "repo", "delete", repo, "--yes")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error deleting %s: %v %s\n", repo, err, stderr.String())
		return
	}
	color.New(color.FgGreen).Printf("✅ Successfully deleted %s.\n", repo)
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

	err := rootCmd.ExecuteContext(ctx)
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
