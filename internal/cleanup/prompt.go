package cleanup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	cliBrowser "github.com/cli/browser"
	"github.com/cli/go-gh/v2/pkg/browser"
	"github.com/fatih/color"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

// openURL opens a web page. Tests replace it with a fake.
var openURL = func(url string) error {
	// Browsers log to the terminal. A nil writer discards that output
	// without waiting for the browser to exit.
	cliBrowser.Stdout, cliBrowser.Stderr = nil, nil
	return browser.New("", nil, nil).Browse(url)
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
func confirmDelete(ctx context.Context, input *scanner, fork github.Repo, openPRs []github.PullRequest, skipConfirmation bool) (bool, error) {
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
