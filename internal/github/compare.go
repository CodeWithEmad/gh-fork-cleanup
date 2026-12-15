package github

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// Compare reports how far the default branch of fork is from its parent's.
func Compare(ctx context.Context, fork Repo) (*Comparison, error) {
	if fork.Parent.NameWithOwner == "" || fork.Parent.DefaultBranchRef.Name == "" || fork.DefaultBranchRef.Name == "" {
		return nil, errors.New("missing required repository information")
	}

	return compareWithParent(ctx, fork, fork.Parent.DefaultBranchRef.Name, fork.DefaultBranchRef.Name)
}

// compareWithParent compares a branch of the fork against a branch of its parent.
func compareWithParent(ctx context.Context, fork Repo, base, head string) (*Comparison, error) {
	// With the same owner on both sides, "owner:branch" names the parent's own
	// branch and would always report nothing ahead.
	if owner, _, _ := strings.Cut(fork.Parent.NameWithOwner, "/"); strings.EqualFold(owner, fork.Owner.Login) {
		return nil, errors.New("cannot compare a fork with a parent owned by the same account")
	}

	var comparison Comparison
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
	stdout, stderr, err := Exec(ctx, "api", "--paginate", "repos/"+repo+"/branches?per_page=100",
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

// AheadBranch is a branch of a fork with commits its parent does not have.
type AheadBranch struct {
	Name    string
	AheadBy int
}

// UnpushedBranches returns the branches of fork, not only the default one, that
// have commits the parent does not have.
func UnpushedBranches(ctx context.Context, fork Repo) ([]AheadBranch, error) {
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

	var unpushed []AheadBranch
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
			unpushed = append(unpushed, AheadBranch{Name: name, AheadBy: comparison.AheadBy})
		}
	}
	return unpushed, nil
}
