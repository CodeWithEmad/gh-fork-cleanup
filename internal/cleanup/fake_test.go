package cleanup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/fatih/color"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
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
	realExec, realStdout, realStderr, realColorOutput, realNoColor := github.Exec, os.Stdout, os.Stderr, color.Output, color.NoColor
	t.Cleanup(func() {
		github.Exec, os.Stdout, os.Stderr, color.Output, color.NoColor = realExec, realStdout, realStderr, realColorOutput, realNoColor
	})
	github.Exec, os.Stdout, os.Stderr, color.Output, color.NoColor = f.exec(t), out, out, out, true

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

// oneFork is a fake with a single fork and no pull requests.
func oneFork() *fakeGitHub {
	return &fakeGitHub{prPages: []string{noPRs}, forkPages: []string{page("", fork("me/a", "ADMIN"))}}
}
