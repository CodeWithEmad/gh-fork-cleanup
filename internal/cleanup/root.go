package cleanup

import (
	"fmt"
	"slices"
	"strings"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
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

// options are the command line flags.
type options struct {
	force, skipConfirmation, reverse bool
	order                            string
}

func parseOptions(cmd *cobra.Command) (o options, err error) {
	flags := cmd.Flags()
	if o.force, err = flags.GetBool("force"); err != nil {
		return o, err
	}
	if o.skipConfirmation, err = flags.GetBool("skip-confirmation"); err != nil {
		return o, err
	}
	if o.reverse, err = flags.GetBool("reverse"); err != nil {
		return o, err
	}
	if o.order, err = flags.GetString("sort"); err != nil {
		return o, err
	}
	if !slices.Contains(sortOrders, o.order) {
		return o, fmt.Errorf("unknown sort order %q, use one of: %s", o.order, strings.Join(sortOrders, ", "))
	}
	return o, nil
}

// result counts what happened to the forks. The rest were skipped.
type result struct {
	deleted, failed, notReviewed int
}

func (r result) summary(total int) string {
	s := fmt.Sprintf("Deleted %d, skipped %d", r.deleted, total-r.deleted-r.failed-r.notReviewed)
	if r.failed > 0 {
		s += fmt.Sprintf(", failed %d", r.failed)
	}
	if r.notReviewed > 0 {
		s += fmt.Sprintf(", not reviewed %d", r.notReviewed)
	}
	return s
}

func cleanupForks(cmd *cobra.Command, _ []string) error {
	// retrieve the context set in the main function
	ctx := cmd.Context()

	opts, err := parseOptions(cmd)
	if err != nil {
		return err
	}

	reposWithPRs, err := withSpinner(ctx, "Fetching your pull requests", github.PullRequests)
	if err != nil {
		return err
	}
	forks, err := withSpinner(ctx, "Fetching your forks", github.Forks)
	if err != nil {
		return err
	}

	if len(forks) == 0 {
		fmt.Println("No forked repositories found.")
		return nil
	}

	color.New(color.FgCyan, color.Bold).Printf("📦 Found %d forks\n", len(forks))
	sortForks(forks, reposWithPRs, opts.order)
	if opts.reverse {
		slices.Reverse(forks)
	}

	color.New(color.FgYellow).Println("⚠️  Deletion is permanent and checks can miss things. Use at your own risk.")

	input := newScanner(cmd.InOrStdin())
	var res result
	if opts.force {
		res, err = forceForks(ctx, input, forks, reposWithPRs)
	} else {
		res, err = reviewForks(ctx, input, forks, reposWithPRs, opts.skipConfirmation)
	}
	if err != nil {
		return err
	}
	// Ctrl+C during the last deletion must not look like success
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Println()
	color.New(color.FgCyan, color.Bold).Printf("✨ Process complete! %s.\n", res.summary(len(forks)))

	return nil
}
