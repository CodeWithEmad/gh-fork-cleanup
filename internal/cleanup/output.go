package cleanup

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/term"
	"github.com/fatih/color"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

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

// printReasons shows what could be lost by deleting a fork.
func printReasons(reasons []string) {
	for _, reason := range reasons {
		color.New(color.FgRed).Printf("   ⚠️  %s\n", reason)
	}
}

// printFork shows what the user needs to know before deciding about a fork.
func printFork(ctx context.Context, position string, fork github.Repo, open, closed, merged []github.PullRequest) {
	fmt.Print("\n")
	color.New(color.FgGreen, color.Bold).Printf("📂 Repository (%s): %s\n", position, fork.NameWithOwner)
	color.New(color.FgBlue).Printf("   🔄 Forked from: %s\n", fork.Parent.NameWithOwner)
	if fork.IsArchived {
		color.New(color.FgRed).Println("   📦 This repository is archived")
	}

	// Show commit comparison information
	comparison, err := github.Compare(ctx, fork)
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

// printPRs lists the newest pull requests of prs.
func printPRs(prs []github.PullRequest) {
	const limit = 5
	for _, pr := range prs[:min(len(prs), limit)] {
		color.New(color.FgYellow).Printf("      #%d: %s\n", pr.Number, pr.Title)
		color.New(color.FgBlue).Printf("      URL: %s\n", pr.URL)
	}
	if hidden := len(prs) - limit; hidden > 0 {
		fmt.Printf("      ...and %d more\n", hidden)
	}
}

// splitByState groups pull requests by state. Unknown states count as open.
func splitByState(prs []github.PullRequest) (open, closed, merged []github.PullRequest) {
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
