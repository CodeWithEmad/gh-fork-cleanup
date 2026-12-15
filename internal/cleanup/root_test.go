package cleanup

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

func TestForceAndSkipConfirmationAreExclusive(t *testing.T) {
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--force", "--skip-confirmation"})
	if err := cmd.ExecuteContext(context.Background()); err == nil {
		t.Error("want an error when both flags are set")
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

func TestArgumentsAreRejected(t *testing.T) {
	f := oneFork()
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--force", "me/a"})
	original := github.Exec
	t.Cleanup(func() { github.Exec = original })
	github.Exec = f.exec(t)
	cmd.SetIn(strings.NewReader("1\n"))
	if err := cmd.ExecuteContext(context.Background()); err == nil || len(f.deleted) != 0 {
		t.Errorf("err %v, deleted %v: want an error and nothing deleted", err, f.deleted)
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
		{
			name: "progress and totals", input: "y\nn\n", want: []string{"me/a"},
			shows: []string{"Repository (1/2): me/a", "Repository (2/2): me/b", "Deleted 1, skipped 1."},
		},
		{name: "quit at once", input: "q\ny\n", shows: []string{"Deleted 0, skipped 0, not reviewed 2."}},
		{name: "quit after deleting", input: "y\nQ\n", want: []string{"me/a"}, shows: []string{"Deleted 1, skipped 0, not reviewed 1."}},
		{name: "quit after open in browser", input: "o\nq\ny\n", shows: []string{"not reviewed 2."}},
		{name: "quit at the second confirmation", prs: prPage("", openPR("me/a")), input: "y\nq\ny\n", shows: []string{"not reviewed 2."}},
		{
			name: "failed deletion", input: "y\ny\n", fail: "repo delete me/a", want: []string{"me/b"},
			shows: []string{"Deleted 1, skipped 0, failed 1."},
		},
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
