package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gh fork-cleanup",
		Short: "Clean up your GitHub forks",
		Long: `A CLI tool to help you clean up your GitHub forks.
It shows you all your forks, highlighting those that haven't been updated recently
and asks before deleting each one, with an extra confirmation when you could lose work.`,
		Args:          cobra.NoArgs,
		RunE:          cleanupForks,
		SilenceUsage:  true, // Don't show usage on error
		SilenceErrors: true, // Disable cobra error handling. Errors are handled in the main function, we skip some of them
	}
	cmd.Flags().BoolP("skip-confirmation", "s", false, "Skip the extra confirmation for forks with open pull requests or unpushed commits")
	cmd.Flags().BoolP("force", "f", false, "Delete all forks without open pull requests or unpushed commits, after one confirmation")
	cmd.Flags().BoolP("help", "h", false, "Show help for the fork-cleanup extension")
	cmd.Flags().String("sort", "updated", "Order of forks: "+strings.Join(sortOrders, ", "))
	cmd.Flags().BoolP("reverse", "r", false, "Reverse the order of forks")
	cmd.MarkFlagsMutuallyExclusive("force", "skip-confirmation")
	return cmd
}

func cleanupForks(cmd *cobra.Command, _ []string) error {
	// retrieve the context set in the main function
	ctx := cmd.Context()

	// Get flags
	force, err := cmd.Flags().GetBool("force")
	if err != nil {
		return err
	}
	skipConfirmation, err := cmd.Flags().GetBool("skip-confirmation")
	if err != nil {
		return err
	}
	order, err := cmd.Flags().GetString("sort")
	if err != nil {
		return err
	}
	if !slices.Contains(sortOrders, order) {
		return fmt.Errorf("unknown sort order %q, use one of: %s", order, strings.Join(sortOrders, ", "))
	}
	reverse, err := cmd.Flags().GetBool("reverse")
	if err != nil {
		return err
	}

	reposWithPRs, err := withSpinner(ctx, "Fetching your pull requests", getPullRequests)
	if err != nil {
		return err
	}
	forks, err := withSpinner(ctx, "Fetching your forks", getForks)
	if err != nil {
		return err
	}

	if len(forks) == 0 {
		fmt.Println("No forked repositories found.")
		return nil
	}

	color.New(color.FgCyan, color.Bold).Printf("📦 Found %d forks\n", len(forks))
	sortForks(forks, reposWithPRs, order)
	if reverse {
		slices.Reverse(forks)
	}

	color.New(color.FgYellow).Println("⚠️  Deletion is permanent and checks can miss things. Use at your own risk.")

	input := newScanner(cmd.InOrStdin())
	var safeToDelete []string // collected with --force, deleted after confirmation
	var deleted, failed, notReviewed int
	for i, fork := range forks {
		if err := ctx.Err(); err != nil {
			return err
		}
		open, closed, merged := splitByState(reposWithPRs[fork.NameWithOwner])
		printFork(ctx, fmt.Sprintf("%d/%d", i+1, len(forks)), fork, open, closed, merged)

		if force {
			if reasons := reasonsToKeep(ctx, fork, open); len(reasons) > 0 {
				printReasons(reasons)
				color.New(color.FgBlue).Printf("🛡️  Keeping %s\n", fork.NameWithOwner)
			} else {
				safeToDelete = append(safeToDelete, fork.NameWithOwner)
			}
			continue
		}

		confirmed, err := confirmDelete(ctx, input, fork, open, skipConfirmation)
		if errors.Is(err, errQuit) {
			notReviewed = len(forks) - i
			break
		}
		if err != nil {
			return fmt.Errorf("error reading input: %w", err)
		}
		if !confirmed {
			color.New(color.FgBlue).Printf("⏭️  Skipping %s...\n", fork.NameWithOwner)
			continue
		}
		if deleteRepo(ctx, fork.NameWithOwner) {
			deleted++
		} else {
			failed++
		}
	}

	if force {
		if deleted, failed, err = deleteAll(ctx, input, safeToDelete); err != nil {
			return err
		}
	}
	// Ctrl+C during the last deletion must not look like success
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Println()
	summary := fmt.Sprintf("Deleted %d, skipped %d", deleted, len(forks)-deleted-failed-notReviewed)
	if failed > 0 {
		summary += fmt.Sprintf(", failed %d", failed)
	}
	if notReviewed > 0 {
		summary += fmt.Sprintf(", not reviewed %d", notReviewed)
	}
	color.New(color.FgCyan, color.Bold).Printf("✨ Process complete! %s.\n", summary)

	return nil
}
