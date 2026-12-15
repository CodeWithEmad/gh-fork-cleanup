package cleanup

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	cliBrowser "github.com/cli/browser"
)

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

func TestOpenInBrowserAsksAgain(t *testing.T) {
	var opened []string
	original := openURL
	t.Cleanup(func() { openURL = original })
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

func TestBrowserFailureStillAsks(t *testing.T) {
	original := openURL
	t.Cleanup(func() { openURL = original })
	openURL = func(string) error { return errors.New("no browser") }

	f := oneFork()
	out := f.run(t, "o\ny\n")
	if !strings.Contains(out, "Error opening URL") || len(f.deleted) != 1 {
		t.Errorf("deleted %v, output:\n%s", f.deleted, out)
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
