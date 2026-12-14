package cleanup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

func getCommitComparison(ctx context.Context, fork Repo) (*CommitComparison, error) {
	if fork.Parent.NameWithOwner == "" || fork.Parent.DefaultBranchRef.Name == "" || fork.DefaultBranchRef.Name == "" {
		return nil, fmt.Errorf("missing required repository information")
	}

	return compareWithParent(ctx, fork, fork.Parent.DefaultBranchRef.Name, fork.DefaultBranchRef.Name)
}

// compareWithParent compares a branch of the fork against a branch of its parent.
func compareWithParent(ctx context.Context, fork Repo, base, head string) (*CommitComparison, error) {
	// With the same owner on both sides, "owner:branch" names the parent's own
	// branch and would always report nothing ahead.
	if owner, _, _ := strings.Cut(fork.Parent.NameWithOwner, "/"); strings.EqualFold(owner, fork.Owner.Login) {
		return nil, errors.New("cannot compare a fork with a parent owned by the same account")
	}

	var comparison CommitComparison
	if err := ghJSON(ctx, &comparison, "api", fmt.Sprintf("repos/%s/compare/%s...%s:%s",
		fork.Parent.NameWithOwner,
		escapeBranch(base),
		fork.Owner.Login,
		escapeBranch(head),
	)); err != nil {
		return nil, fmt.Errorf("error comparing repositories: %w", err)
	}

	return &comparison, nil
}

// escapeBranch escapes a branch name for use in a URL path, keeping slashes.
func escapeBranch(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// getBranches returns the head commit of every branch of repo, by branch name.
func getBranches(ctx context.Context, repo string) (map[string]string, error) {
	stdout, stderr, err := ghExec(ctx, "api", "--paginate", "repos/"+repo+"/branches?per_page=100",
		"--jq", `.[] | "\(.name) \(.commit.sha)"`)
	if err != nil {
		return nil, fmt.Errorf("error listing branches of %s: %w\nOutput: %s", repo, err, stderr.String())
	}

	branches := make(map[string]string)
	for line := range strings.Lines(stdout.String()) {
		if name, sha, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			branches[name] = sha
		}
	}
	return branches, nil
}

// unpushedBranches describes the branches of fork, not only the default one,
// that have commits the parent does not have.
func unpushedBranches(ctx context.Context, fork Repo) ([]string, error) {
	if fork.Parent.NameWithOwner == "" {
		return nil, errors.New("parent repository is not available")
	}
	branches, err := getBranches(ctx, fork.NameWithOwner)
	if err != nil {
		return nil, err
	}
	parentBranches, err := getBranches(ctx, fork.Parent.NameWithOwner)
	if err != nil {
		return nil, err
	}

	// A branch pointing at the head of any parent branch has nothing of its own
	inParent := make(map[string]bool, len(parentBranches))
	for _, sha := range parentBranches {
		inParent[sha] = true
	}

	var unpushed []string
	for _, name := range slices.Sorted(maps.Keys(branches)) {
		if inParent[branches[name]] {
			continue
		}
		base := fork.Parent.DefaultBranchRef.Name
		if _, ok := parentBranches[name]; ok {
			base = name
		}
		comparison, err := compareWithParent(ctx, fork, base, name)
		if err != nil {
			return nil, fmt.Errorf("branch %s: %w", name, err)
		}
		if comparison.AheadBy > 0 {
			unpushed = append(unpushed, fmt.Sprintf("branch %s is %d commit(s) ahead", name, comparison.AheadBy))
		}
	}
	return unpushed, nil
}

// reasonsToKeep lists what could be lost by deleting fork.
func reasonsToKeep(ctx context.Context, fork Repo, openPRs []PullRequestInfo) []string {
	var reasons []string
	if len(openPRs) > 0 {
		reasons = append(reasons, fmt.Sprintf("%d open pull request(s)", len(openPRs)))
	}
	unpushed, err := unpushedBranches(ctx, fork)
	if err != nil {
		return append(reasons, fmt.Sprintf("could not check for unpushed commits: %v", err))
	}
	return append(reasons, unpushed...)
}
