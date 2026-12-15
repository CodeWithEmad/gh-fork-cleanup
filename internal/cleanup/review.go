package cleanup

import (
	"context"
	"errors"
	"fmt"

	"github.com/fatih/color"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/github"
)

// showFork prints a fork with its position in the list and returns its open
// pull requests.
func showFork(ctx context.Context, i, total int, fork github.Repo, prs []github.PullRequest) []github.PullRequest {
	open, closed, merged := splitByState(prs)
	printFork(ctx, fmt.Sprintf("%d/%d", i+1, total), fork, open, closed, merged)
	return open
}

// reviewForks asks about each fork and deletes the confirmed ones.
func reviewForks(ctx context.Context, input *scanner, forks []github.Repo, prs map[string][]github.PullRequest, skipConfirmation bool) (res result, err error) {
	for i, fork := range forks {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		open := showFork(ctx, i, len(forks), fork, prs[fork.NameWithOwner])

		confirmed, err := confirmDelete(ctx, input, fork, open, skipConfirmation)
		switch {
		case errors.Is(err, errQuit):
			res.notReviewed = len(forks) - i
			return res, nil
		case err != nil:
			return res, fmt.Errorf("error reading input: %w", err)
		case !confirmed:
			color.New(color.FgBlue).Printf("⏭️  Skipping %s...\n", fork.NameWithOwner)
		case deleteRepo(ctx, fork.NameWithOwner):
			res.deleted++
		default:
			res.failed++
		}
	}
	return res, nil
}

// forceForks keeps every fork with something to lose and deletes the others
// after a single confirmation.
func forceForks(ctx context.Context, input *scanner, forks []github.Repo, prs map[string][]github.PullRequest) (res result, err error) {
	var safeToDelete []string
	for i, fork := range forks {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		open := showFork(ctx, i, len(forks), fork, prs[fork.NameWithOwner])

		if reasons := reasonsToKeep(ctx, fork, open); len(reasons) > 0 {
			printReasons(reasons)
			color.New(color.FgBlue).Printf("🛡️  Keeping %s\n", fork.NameWithOwner)
		} else {
			safeToDelete = append(safeToDelete, fork.NameWithOwner)
		}
	}

	res.deleted, res.failed, err = deleteAll(ctx, input, safeToDelete)
	return res, err
}

// reasonsToKeep lists what could be lost by deleting fork.
func reasonsToKeep(ctx context.Context, fork github.Repo, openPRs []github.PullRequest) []string {
	var reasons []string
	if len(openPRs) > 0 {
		reasons = append(reasons, fmt.Sprintf("%d open pull request(s)", len(openPRs)))
	}
	unpushed, err := github.UnpushedBranches(ctx, fork)
	if err != nil {
		return append(reasons, fmt.Sprintf("could not check for unpushed commits: %v", err))
	}
	for _, branch := range unpushed {
		reasons = append(reasons, fmt.Sprintf("branch %s is %d commit(s) ahead", branch.Name, branch.AheadBy))
	}
	return reasons
}
