package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
