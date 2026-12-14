package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	cliBrowser "github.com/cli/browser"
	"github.com/fatih/color"
)

func fork(name, permission string) string {
	owner, _, _ := strings.Cut(name, "/")
	return `{"nameWithOwner":"` + name + `","viewerPermission":"` + permission + `",
		"owner":{"login":"` + owner + `"},
		"parent":{"nameWithOwner":"up/stream","defaultBranchRef":{"name":"main"}},
		"defaultBranchRef":{"name":"main"}}`
}

// connection is one page of a GraphQL connection of the viewer. An empty next
// cursor marks the last page.
func connection(field, next string, nodes ...string) string {
	return fmt.Sprintf(`{"data":{"viewer":{%q:{"nodes":[%s],"pageInfo":{"hasNextPage":%t,"endCursor":%q}}}}}`,
		field, strings.Join(nodes, ","), next != "", next)
}

func page(next string, forks ...string) string {
	return connection("repositories", next, forks...)
}

func prPage(next string, prs ...string) string {
	return connection("pullRequests", next, prs...)
}

func pr(repo, state string, number int) string {
	return fmt.Sprintf(`{"headRepository":{"nameWithOwner":%q},"state":%q,"number":%d}`, repo, state, number)
}

func openPR(repo string) string {
	return pr(repo, "OPEN", 1)
}

var noPRs = prPage("")

// fakeGitHub answers the gh calls made by cleanupForks. It never reaches GitHub.
type fakeGitHub struct {
	prPages   []string
	forkPages []string

	ahead    map[string]int    // compare head ("owner:branch") to commits ahead; -1 fails
	branches map[string]string // repository to "name sha" lines
	fail     string            // gh calls containing this fail

	deleted []string
}

func (f *fakeGitHub) exec(t *testing.T) func(context.Context, ...string) (bytes.Buffer, bytes.Buffer, error) {
	prPage, forkPage := 0, 0
	return func(_ context.Context, args ...string) (stdout, stderr bytes.Buffer, err error) {
		all := strings.Join(args, " ")
		switch {
		case f.fail != "" && strings.Contains(all, f.fail):
			err = errors.New("gh failed")
		case args[0] == "repo" && args[1] == "delete":
			f.deleted = append(f.deleted, args[2])
		case strings.Contains(all, "pullRequests("):
			stdout.WriteString(f.prPages[prPage])
			prPage++
		case strings.Contains(all, "repositories("):
			stdout.WriteString(f.forkPages[forkPage])
			forkPage++
		case strings.Contains(all, "/branches?"):
			repo, _, _ := strings.Cut(strings.TrimPrefix(args[2], "repos/"), "/branches?")
			stdout.WriteString(f.branches[repo])
		case strings.Contains(all, "/compare/"):
			_, head, _ := strings.Cut(all, "...")
			if f.ahead[head] < 0 {
				err = errors.New("compare failed")
				return
			}
			fmt.Fprintf(&stdout, `{"ahead_by":%d,"behind_by":0}`, f.ahead[head])
		default:
			err = errors.New("unexpected gh call: " + all)
			t.Error(err)
		}
		return
	}
}

// run runs the command against the fake and returns everything it printed.
func (f *fakeGitHub) run(t *testing.T, input string, flags ...string) string {
	t.Helper()
	printed, err := f.execute(t, strings.NewReader(input), flags...)
	if err != nil {
		t.Fatal(err)
	}
	return printed
}

// execute is run for tests that need the command's error.
func (f *fakeGitHub) execute(t *testing.T, input io.Reader, flags ...string) (string, error) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	realExec, realStdout, realStderr, realColorOutput, realNoColor := ghExec, os.Stdout, os.Stderr, color.Output, color.NoColor
	t.Cleanup(func() {
		ghExec, os.Stdout, os.Stderr, color.Output, color.NoColor = realExec, realStdout, realStderr, realColorOutput, realNoColor
	})
	ghExec, os.Stdout, os.Stderr, color.Output, color.NoColor = f.exec(t), out, out, out, true

	args := []string{} // not nil, or cobra reads os.Args
	for _, name := range flags {
		args = append(args, "--"+name)
	}
	cmd := newRootCmd()
	cmd.SetArgs(args)
	cmd.SetIn(input)
	runErr := cmd.ExecuteContext(context.Background())

	printed, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(printed), runErr
}

// cleanup runs the command and returns the repositories it deleted.
func cleanup(t *testing.T, prs string, pages []string, input string, flags ...string) []string {
	t.Helper()
	f := &fakeGitHub{prPages: []string{prs}, forkPages: pages}
	f.run(t, input, flags...)
	return f.deleted
}

func TestDeletionPrompts(t *testing.T) {
	one := []string{page("", fork("me/a", "ADMIN"))}
	tests := []struct {
		name  string
		prs   string
		input string
		flags []string
		want  []string
	}{
		{name: "default is no", prs: noPRs, input: "\n"},
		{name: "closed input deletes nothing", prs: noPRs, input: ""},
		{name: "n skips", prs: noPRs, input: "n\n"},
		{name: "y deletes with full name", prs: noPRs, input: "y\n", want: []string{"me/a"}},
		{name: "open PR needs a full yes", prs: prPage("", openPR("me/a")), input: "y\ny\n"},
		{name: "open PR confirmed", prs: prPage("", openPR("me/a")), input: "y\nyes\n", want: []string{"me/a"}},
		{name: "skip-confirmation", prs: prPage("", openPR("me/a")), input: "y\n", flags: []string{"skip-confirmation"}, want: []string{"me/a"}},
		{name: "force with the count typed", prs: noPRs, input: "1\n", flags: []string{"force"}, want: []string{"me/a"}},
		{name: "force with closed input", prs: noPRs, flags: []string{"force"}},
		{name: "force does not accept y", prs: noPRs, input: "y\n", flags: []string{"force"}},
		{name: "force keeps open PRs", prs: prPage("", openPR("me/a")), input: "1\n", flags: []string{"force"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanup(t, tt.prs, one, tt.input, tt.flags...); !slices.Equal(got, tt.want) {
				t.Errorf("deleted %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAllPagesAreOffered(t *testing.T) {
	pages := []string{page("c1", fork("me/a", "ADMIN")), page("", fork("me/b", "ADMIN"))}
	got := cleanup(t, noPRs, pages, "y\ny\n")
	if want := []string{"me/a", "me/b"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

// Issue #26: GitHub also lists forks where the viewer is only a collaborator.
func TestForksWithoutAdminAreNotOffered(t *testing.T) {
	pages := []string{page("", fork("friend/a", "WRITE"), fork("me/b", "ADMIN"), fork("org/c", "ADMIN"))}
	got := cleanup(t, noPRs, pages, "2\n", "force")
	if want := []string{"me/b", "org/c"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

func TestOpenInBrowserAsksAgain(t *testing.T) {
	var opened []string
	real := openURL
	t.Cleanup(func() { openURL = real })
	openURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}

	got := cleanup(t, noPRs, []string{page("", fork("me/a", "ADMIN"))}, "o\ny\n")
	if want := []string{"me/a"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
	if want := []string{"https://github.com/me/a"}; !slices.Equal(opened, want) {
		t.Errorf("opened %v, want %v", opened, want)
	}
}

func TestOpenPRsBeyondFirstPageStillProtect(t *testing.T) {
	f := &fakeGitHub{
		prPages:   []string{prPage("c1", openPR("me/other")), prPage("", openPR("me/a"))},
		forkPages: []string{page("", fork("me/a", "ADMIN"))},
	}
	f.run(t, "y\ny\n")
	if len(f.deleted) != 0 {
		t.Errorf("deleted %v, want nothing without a full yes", f.deleted)
	}
}

func TestDeletionNamesRepository(t *testing.T) {
	f := &fakeGitHub{prPages: []string{noPRs}, forkPages: []string{page("", fork("me/a", "ADMIN"))}}
	if out := f.run(t, "y\n"); !strings.Contains(out, "Successfully deleted me/a.") {
		t.Errorf("deletion message does not name the repository:\n%s", out)
	}
}

func TestCommitsAheadAreHighlighted(t *testing.T) {
	for ahead, want := range map[int]string{
		2:  "⚠️  Commits: 2 ahead, 0 behind",
		-1: "Could not compare commits",
	} {
		f := &fakeGitHub{
			prPages:   []string{noPRs},
			forkPages: []string{page("", fork("me/a", "ADMIN"))},
			ahead:     map[string]int{"me:main": ahead},
		}
		if out := f.run(t, "n\n"); !strings.Contains(out, want) {
			t.Errorf("ahead=%d: output does not contain %q:\n%s", ahead, want, out)
		}
	}
}

func TestUnpushedBranchesNeedFullYes(t *testing.T) {
	tests := []struct {
		name     string
		branches string
		ahead    map[string]int
		input    string
		want     []string
	}{
		{name: "other branch ahead", branches: "main s1\nwip s2", ahead: map[string]int{"me:wip": 3}, input: "y\ny\n"},
		{name: "confirmed", branches: "main s1\nwip s2", ahead: map[string]int{"me:wip": 3}, input: "y\nyes\n", want: []string{"me/a"}},
		{name: "comparison fails", branches: "wip s2", ahead: map[string]int{"me:wip": -1}, input: "y\ny\n"},
		{name: "special characters are escaped", branches: "fix#1 s2", ahead: map[string]int{"me:fix%231": 1}, input: "y\ny\n"},
		{name: "head exists in parent", branches: "old s1", ahead: map[string]int{"me:old": -1}, input: "y\n", want: []string{"me/a"}},
		{name: "nothing ahead", branches: "main s9", input: "y\n", want: []string{"me/a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitHub{
				prPages:   []string{noPRs},
				forkPages: []string{page("", fork("me/a", "ADMIN"))},
				branches:  map[string]string{"me/a": tt.branches, "up/stream": "main s1"},
				ahead:     tt.ahead,
			}
			f.run(t, tt.input)
			if !slices.Equal(f.deleted, tt.want) {
				t.Errorf("deleted %v, want %v", f.deleted, tt.want)
			}
		})
	}
}

func TestForceKeepsForksWithUnpushedWork(t *testing.T) {
	f := &fakeGitHub{
		prPages:   []string{noPRs},
		forkPages: []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))},
		branches:  map[string]string{"me/a": "wip s2", "up/stream": "main s1"},
		ahead:     map[string]int{"me:wip": 1},
	}
	f.run(t, "1\n", "force")
	if want := []string{"me/b"}; !slices.Equal(f.deleted, want) {
		t.Errorf("deleted %v, want %v", f.deleted, want)
	}
}

func TestForceAndSkipConfirmationAreExclusive(t *testing.T) {
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--force", "--skip-confirmation"})
	if err := cmd.ExecuteContext(context.Background()); err == nil {
		t.Error("want an error when both flags are set")
	}
}

func TestClosedAndMergedPRsAreListed(t *testing.T) {
	f := &fakeGitHub{
		prPages:   []string{prPage("", pr("me/a", "CLOSED", 7), pr("me/a", "MERGED", 8))},
		forkPages: []string{page("", fork("me/a", "ADMIN"))},
	}
	out := f.run(t, "y\n")
	for _, want := range []string{"1 pull request(s) closed without merging", "#7:", "1 merged pull request(s)", "#8:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
	// Only open pull requests need a second confirmation
	if want := []string{"me/a"}; !slices.Equal(f.deleted, want) {
		t.Errorf("deleted %v, want %v", f.deleted, want)
	}
}

func TestSort(t *testing.T) {
	pushed := func(name, at string) string {
		return strings.Replace(fork(name, "ADMIN"), "{", `{"pushedAt":"`+at+`",`, 1)
	}
	// Listed as GitHub returns them: most recently updated first
	forks := page("", pushed("me/a", "2024"), pushed("me/b", "2026"), pushed("me/c", "2025"))

	for flags, want := range map[string][]string{
		"sort=updated":         {"me/a", "me/b", "me/c"},
		"sort=updated reverse": {"me/c", "me/b", "me/a"},
		"sort=pushed":          {"me/b", "me/c", "me/a"},
		"sort=prs":             {"me/c", "me/a", "me/b"},
	} {
		f := &fakeGitHub{prPages: []string{prPage("", openPR("me/c"))}, forkPages: []string{forks}}
		f.run(t, "y\ny\ny\n", append(strings.Fields(flags), "skip-confirmation")...)
		if !slices.Equal(f.deleted, want) {
			t.Errorf("%s: order %v, want %v", flags, f.deleted, want)
		}
	}
}

func TestSortRandomKeepsEveryFork(t *testing.T) {
	pages := []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))}
	got := cleanup(t, noPRs, pages, "y\ny\n", "sort=random")
	slices.Sort(got)
	if want := []string{"me/a", "me/b"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

func TestUnknownSortOrderFails(t *testing.T) {
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--sort=size"})
	if err := cmd.ExecuteContext(context.Background()); err == nil {
		t.Error("want an error for an unknown sort order")
	}
}

func TestReadStopsWhenCanceled(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close() // lets the pending scan finish
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := newScanner(r).Read(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}

// oneFork is a fake with a single fork and no pull requests.
func oneFork() *fakeGitHub {
	return &fakeGitHub{prPages: []string{noPRs}, forkPages: []string{page("", fork("me/a", "ADMIN"))}}
}

func TestFetchFailuresDeleteNothing(t *testing.T) {
	badJSON := oneFork()
	badJSON.prPages = []string{"not json"}

	for name, f := range map[string]*fakeGitHub{
		"pull requests":   {fail: "pullRequests("},
		"forks":           {prPages: []string{noPRs}, fail: "repositories("},
		"unreadable JSON": badJSON,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.execute(t, strings.NewReader("1\n"), "force"); err == nil {
				t.Error("want an error")
			}
			if len(f.deleted) != 0 {
				t.Errorf("deleted %v, want nothing", f.deleted)
			}
		})
	}
}

func TestInputFailureDeletesNothing(t *testing.T) {
	realOpen := openURL
	t.Cleanup(func() { openURL = realOpen })
	openURL = func(string) error { return nil }

	// The input breaks at the first, second and third prompt
	for _, answered := range []string{"", "o\n", "y\n"} {
		f := oneFork()
		f.prPages = []string{prPage("", openPR("me/a"))}
		input := io.MultiReader(strings.NewReader(answered), iotest.ErrReader(errors.New("broken input")))

		if _, err := f.execute(t, input); err == nil || !strings.Contains(err.Error(), "broken input") {
			t.Errorf("after %q: got error %v", answered, err)
		}
		if len(f.deleted) != 0 {
			t.Errorf("after %q: deleted %v, want nothing", answered, f.deleted)
		}
	}
}

func TestFailedBranchListingNeedsFullYes(t *testing.T) {
	f := oneFork()
	f.fail = "/branches?"
	out := f.run(t, "y\ny\n")
	if len(f.deleted) != 0 || !strings.Contains(out, "could not check for unpushed commits") {
		t.Errorf("deleted %v, output:\n%s", f.deleted, out)
	}
}

func TestUnavailableParentNeedsFullYes(t *testing.T) {
	f := oneFork()
	f.forkPages = []string{page("", `{"nameWithOwner":"me/a","viewerPermission":"ADMIN","isArchived":true,"parent":null}`)}
	out := f.run(t, "y\ny\n")
	for _, want := range []string{"archived", "Could not compare commits", "parent repository is not available"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
	if len(f.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", f.deleted)
	}
}

func TestFailedDeletionContinues(t *testing.T) {
	f := oneFork()
	f.forkPages = []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))}
	f.fail = "repo delete me/a"
	out := f.run(t, "y\ny\n")
	if want := []string{"me/b"}; !slices.Equal(f.deleted, want) || !strings.Contains(out, "Error deleting me/a") {
		t.Errorf("deleted %v, output:\n%s", f.deleted, out)
	}
}

func TestBrowserFailureStillAsks(t *testing.T) {
	real := openURL
	t.Cleanup(func() { openURL = real })
	openURL = func(string) error { return errors.New("no browser") }

	f := oneFork()
	out := f.run(t, "o\ny\n")
	if !strings.Contains(out, "Error opening URL") || len(f.deleted) != 1 {
		t.Errorf("deleted %v, output:\n%s", f.deleted, out)
	}
}

func TestMessages(t *testing.T) {
	var many []string
	for i := range 6 {
		many = append(many, pr("me/a", "MERGED", i))
	}
	noForks, longList, nothingSafe := oneFork(), oneFork(), oneFork()
	noForks.forkPages = []string{page("")}
	longList.prPages = []string{prPage("", many...)}
	nothingSafe.prPages = []string{prPage("", openPR("me/a"))}

	for _, tt := range []struct {
		fake  *fakeGitHub
		flags []string
		want  string
	}{
		{fake: noForks, want: "No forked repositories found."},
		{fake: longList, want: "...and 1 more"},
		{fake: nothingSafe, flags: []string{"force"}, want: "No fork can be deleted without risk"},
	} {
		if out := tt.fake.run(t, "", tt.flags...); !strings.Contains(out, tt.want) {
			t.Errorf("output does not contain %q:\n%s", tt.want, out)
		}
	}
}

func TestExitCodes(t *testing.T) {
	realArgs, realExec, realStdout, realStderr := os.Args, ghExec, os.Stdout, os.Stderr
	t.Cleanup(func() { os.Args, ghExec, os.Stdout, os.Stderr = realArgs, realExec, realStdout, realStderr })
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	ghExec, os.Stdout, os.Stderr = (&fakeGitHub{fail: "api"}).exec(t), devNull, devNull

	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for _, tt := range []struct {
		ctx  context.Context
		arg  string
		want int
	}{
		{ctx: context.Background(), arg: "--help", want: 0},
		{ctx: context.Background(), arg: "--sort=size", want: 1},
		{ctx: canceled, arg: "--force", want: 130},
	} {
		os.Args = []string{"gh-fork-cleanup", tt.arg}
		if got := run(tt.ctx); got != tt.want {
			t.Errorf("%s: exit code %d, want %d", tt.arg, got, tt.want)
		}
	}
}

// "owner:branch" would address the parent itself and report nothing ahead.
func TestSameOwnerAsParentNeedsFullYes(t *testing.T) {
	f := oneFork()
	f.forkPages = []string{page("", fork("up/a", "ADMIN"))}
	f.branches = map[string]string{"up/a": "wip s2", "up/stream": "main s1"}
	f.run(t, "y\ny\n")
	if len(f.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", f.deleted)
	}
}

func TestArgumentsAreRejected(t *testing.T) {
	f := oneFork()
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--force", "me/a"})
	real := ghExec
	t.Cleanup(func() { ghExec = real })
	ghExec = f.exec(t)
	cmd.SetIn(strings.NewReader("1\n"))
	if err := cmd.ExecuteContext(context.Background()); err == nil || len(f.deleted) != 0 {
		t.Errorf("err %v, deleted %v: want an error and nothing deleted", err, f.deleted)
	}
}

// A colored gh response is not valid JSON.
func TestForcedColorIsIgnored(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("GH_FORCE_TTY", "1")
	realArgs, realStdout := os.Args, os.Stdout
	t.Cleanup(func() { os.Args, os.Stdout = realArgs, realStdout })
	os.Args = []string{"gh-fork-cleanup", "--help"}
	os.Stdout, _ = os.CreateTemp(t.TempDir(), "help")

	run(context.Background())

	for _, name := range []string{"CLICOLOR_FORCE", "GH_FORCE_TTY"} {
		if value, set := os.LookupEnv(name); set {
			t.Errorf("%s is still set to %q", name, value)
		}
	}
}

func TestAnswers(t *testing.T) {
	two := []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))}
	for _, tt := range []struct {
		name  string
		input string
		flags []string
		want  []string
	}{
		{name: "a last line without newline is used only once", input: "y", want: []string{"me/a"}},
		{name: "capitals and spaces", input: "  Y \nn\n", want: []string{"me/a"}},
		{name: "yes is not y", input: "yes\nyes\n"},
		{name: "o twice does not delete", input: "o\no\n"},
		{name: "force with another number", input: "1\n", flags: []string{"force"}},
		{name: "force with more than the number", input: "2 2\n", flags: []string{"force"}},
		{name: "force with spaces around the number", input: " 2 \n", flags: []string{"force"}, want: []string{"me/a", "me/b"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			realOpen := openURL
			t.Cleanup(func() { openURL = realOpen })
			openURL = func(string) error { return nil }

			if got := cleanup(t, noPRs, two, tt.input, tt.flags...); !slices.Equal(got, tt.want) {
				t.Errorf("deleted %v, want %v", got, tt.want)
			}
		})
	}
}

// Ctrl+C while a repository is being deleted must not report success.
func TestInterruptedDeletionIsReported(t *testing.T) {
	for name, input := range map[string]string{"prompt": "y\n", "force": "1\n"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			f := oneFork()
			fake := f.exec(t)
			real := ghExec
			t.Cleanup(func() { ghExec = real })
			ghExec = func(c context.Context, args ...string) (bytes.Buffer, bytes.Buffer, error) {
				if args[0] == "repo" {
					cancel()
				}
				return fake(c, args...)
			}

			cmd := newRootCmd()
			if name == "force" {
				cmd.SetArgs([]string{"--force"})
			} else {
				cmd.SetArgs([]string{})
			}
			cmd.SetIn(strings.NewReader(input))
			if err := cmd.ExecuteContext(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want context.Canceled", err)
			}
		})
	}
}

// Browsers log to the terminal, which would bury the next prompt.
func TestBrowserOutputIsHidden(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses shell scripts as browsers")
	}
	// The two ways a browser is launched: one set by the user, or the system default
	for _, launcher := range []string{"GH_BROWSER", "xdg-open"} {
		t.Run(launcher, func(t *testing.T) {
			dir := t.TempDir()
			opened := filepath.Join(dir, "opened")
			script := "#!/bin/sh\necho noise\necho noise >&2\nprintf %s \"$1\" > " + opened + "\n"
			if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			t.Setenv("GH_CONFIG_DIR", dir)
			t.Setenv("BROWSER", "")
			t.Setenv("GH_BROWSER", "")
			if launcher == "GH_BROWSER" {
				t.Setenv("GH_BROWSER", filepath.Join(dir, "xdg-open"))
			}

			out, err := os.Create(filepath.Join(dir, "terminal"))
			if err != nil {
				t.Fatal(err)
			}
			realOut, realErr, realCLIOut, realCLIErr := os.Stdout, os.Stderr, cliBrowser.Stdout, cliBrowser.Stderr
			t.Cleanup(func() {
				os.Stdout, os.Stderr, cliBrowser.Stdout, cliBrowser.Stderr = realOut, realErr, realCLIOut, realCLIErr
			})
			os.Stdout, os.Stderr, cliBrowser.Stdout, cliBrowser.Stderr = out, out, out, out

			if err := openURL("https://github.com/me/a"); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(opened); string(got) != "https://github.com/me/a" {
				t.Errorf("opened %q", got)
			}
			if got, _ := os.ReadFile(out.Name()); len(got) != 0 {
				t.Errorf("browser output reached the terminal: %q", got)
			}
		})
	}
}

func TestSpinner(t *testing.T) {
	for _, terminal := range []bool{true, false} {
		out, err := os.Create(filepath.Join(t.TempDir(), "out"))
		if err != nil {
			t.Fatal(err)
		}
		realStdout, realIsTerminal := os.Stdout, isTerminal
		os.Stdout, isTerminal = out, func() bool { return terminal }
		stop := startSpinner(context.Background(), "Fetching forks")
		stop()
		stop() // calling it twice is safe
		os.Stdout, isTerminal = realStdout, realIsTerminal

		got, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if terminal {
			// The line is drawn at once, then blanked so nothing is left behind
			line := "⠋ Fetching forks..."
			want = "\r" + line + "\r" + strings.Repeat(" ", len([]rune(line))) + "\r"
		}
		if string(got) != want {
			t.Errorf("terminal=%t: printed %q, want %q", terminal, got, want)
		}
	}
}

func TestProgressQuitAndSummary(t *testing.T) {
	two := []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))}
	for _, tt := range []struct {
		name  string
		prs   string
		input string
		fail  string
		flags []string
		want  []string
		shows []string
	}{
		{name: "progress and totals", input: "y\nn\n", want: []string{"me/a"},
			shows: []string{"Repository (1/2): me/a", "Repository (2/2): me/b", "Deleted 1, skipped 1."}},
		{name: "quit at once", input: "q\ny\n", shows: []string{"Deleted 0, skipped 0, not reviewed 2."}},
		{name: "quit after deleting", input: "y\nQ\n", want: []string{"me/a"}, shows: []string{"Deleted 1, skipped 0, not reviewed 1."}},
		{name: "quit after open in browser", input: "o\nq\ny\n", shows: []string{"not reviewed 2."}},
		{name: "quit at the second confirmation", prs: prPage("", openPR("me/a")), input: "y\nq\ny\n", shows: []string{"not reviewed 2."}},
		{name: "failed deletion", input: "y\ny\n", fail: "repo delete me/a", want: []string{"me/b"},
			shows: []string{"Deleted 1, skipped 0, failed 1."}},
		{name: "force", input: "2\n", flags: []string{"force"}, want: []string{"me/a", "me/b"}, shows: []string{"Deleted 2, skipped 0."}},
		{name: "force canceled", flags: []string{"force"}, shows: []string{"Deleted 0, skipped 2."}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			realOpen := openURL
			t.Cleanup(func() { openURL = realOpen })
			openURL = func(string) error { return nil }

			f := &fakeGitHub{prPages: []string{noPRs}, forkPages: two, fail: tt.fail}
			if tt.prs != "" {
				f.prPages = []string{tt.prs}
			}
			out := f.run(t, tt.input, tt.flags...)
			if !slices.Equal(f.deleted, tt.want) {
				t.Errorf("deleted %v, want %v", f.deleted, tt.want)
			}
			for _, want := range tt.shows {
				if !strings.Contains(out, want) {
					t.Errorf("output does not contain %q:\n%s", want, out)
				}
			}
		})
	}
}
