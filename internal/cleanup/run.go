// Package cleanup implements the gh fork-cleanup command.
package cleanup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
)

// Run executes the root command and handles context cancellation.
//
// It returns an exit code based on the command execution result.
// If the command is canceled (e.g., by Ctrl+C), it returns 130.
// If an error occurs, it prints the error to stderr and returns 1.
// Otherwise, it returns 0 for a successful execution.
func Run(ctx context.Context) int {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt)
	defer cancel()

	// These make gh color its JSON output, which then cannot be parsed
	_ = os.Unsetenv("CLICOLOR_FORCE")
	_ = os.Unsetenv("GH_FORCE_TTY")

	err := newRootCmd().ExecuteContext(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			// handle the CTRL+C case silently
			return 130 // classic exit code for a SIGINT (Ctrl+C) termination
		}

		fmt.Fprintln(os.Stderr, err)
		return 1 // return a non-zero exit code for any other error
	}

	return 0 // success
}
