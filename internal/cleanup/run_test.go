package cleanup

import (
	"context"
	"os"
	"testing"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

func TestExitCodes(t *testing.T) {
	realArgs, realExec, realStdout, realStderr := os.Args, github.Exec, os.Stdout, os.Stderr
	t.Cleanup(func() { os.Args, github.Exec, os.Stdout, os.Stderr = realArgs, realExec, realStdout, realStderr })
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() })
	github.Exec, os.Stdout, os.Stderr = (&fakeGitHub{fail: "api"}).exec(t), devNull, devNull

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
		if got := Run(tt.ctx); got != tt.want {
			t.Errorf("%s: exit code %d, want %d", tt.arg, got, tt.want)
		}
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

	Run(context.Background())

	for _, name := range []string{"CLICOLOR_FORCE", "GH_FORCE_TTY"} {
		if value, set := os.LookupEnv(name); set {
			t.Errorf("%s is still set to %q", name, value)
		}
	}
}
