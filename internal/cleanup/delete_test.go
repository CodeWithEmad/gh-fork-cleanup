package cleanup

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

func TestDeletionNamesRepository(t *testing.T) {
	f := &fakeGitHub{prPages: []string{noPRs}, forkPages: []string{page("", fork("me/a", "ADMIN"))}}
	if out := f.run(t, "y\n"); !strings.Contains(out, "Successfully deleted me/a.") {
		t.Errorf("deletion message does not name the repository:\n%s", out)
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

func TestFailedDeletionContinues(t *testing.T) {
	f := oneFork()
	f.forkPages = []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))}
	f.fail = "repo delete me/a"
	out := f.run(t, "y\ny\n")
	if want := []string{"me/b"}; !slices.Equal(f.deleted, want) || !strings.Contains(out, "Error deleting me/a") {
		t.Errorf("deleted %v, output:\n%s", f.deleted, out)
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
			original := github.Exec
			t.Cleanup(func() { github.Exec = original })
			github.Exec = func(c context.Context, args ...string) (bytes.Buffer, bytes.Buffer, error) {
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
