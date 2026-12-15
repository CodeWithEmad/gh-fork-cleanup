package cleanup

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/fatih/color"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

// deleteAll lists repos and deletes them once the user types how many there are.
// It returns how many were deleted and how many failed.
func deleteAll(ctx context.Context, input *scanner, repos []string) (deleted, failed int, err error) {
	fmt.Println()
	if len(repos) == 0 {
		fmt.Println("No fork can be deleted without risk of losing work.")
		return 0, 0, nil
	}

	red := color.New(color.FgRed, color.Bold)
	red.Printf("You are about to delete %d repositories:\n", len(repos))
	for _, repo := range repos {
		fmt.Printf("   %s\n", repo)
	}

	answer, err := ask(ctx, input, red, fmt.Sprintf("❗ Type %d to delete them, anything else cancels: ", len(repos)))
	if err != nil {
		return 0, 0, fmt.Errorf("error reading input: %w", err)
	}
	if answer != strconv.Itoa(len(repos)) {
		color.New(color.FgBlue).Println("Cancelled. Nothing was deleted.")
		return 0, 0, nil
	}

	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return deleted, failed, err
		}
		if deleteRepo(ctx, repo) {
			deleted++
		} else {
			failed++
		}
	}
	return deleted, failed, nil
}

// deleteRepo deletes a repository and reports whether it worked. A failure is
// printed and does not stop the run.
func deleteRepo(ctx context.Context, repo string) bool {
	color.New(color.FgRed).Printf("🗑️  Deleting %s...\n", repo)
	if err := github.Delete(ctx, repo); err != nil {
		fmt.Fprintf(os.Stderr, "Error deleting %s: %v\n", repo, err)
		return false
	}
	color.New(color.FgGreen).Printf("✅ Successfully deleted %s.\n", repo)
	return true
}
