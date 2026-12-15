package github

import (
	"context"
	"fmt"
	"slices"
)

// PullRequests returns the pull requests of the viewer, newest first, by the
// repository holding their branch.
func PullRequests(ctx context.Context) (map[string][]PullRequest, error) {
	// GraphQL query to get all PRs with pagination
	query := `
		query($after: String) {
			viewer {
				pullRequests(first: 100, after: $after, orderBy: {field: CREATED_AT, direction: DESC}) {
					nodes {
						headRepository {
							nameWithOwner
						}
						number
						state
						title
						url
					}
					pageInfo {
						hasNextPage
						endCursor
					}
				}
			}
		}
	`

	prs, err := viewerNodes[PullRequest](ctx, query, "pullRequests")
	if err != nil {
		return nil, fmt.Errorf("error fetching pull requests: %w", err)
	}

	// Map repositories to their PRs
	reposWithPRs := make(map[string][]PullRequest)
	for _, pr := range prs {
		if name := pr.HeadRepository.NameWithOwner; name != "" {
			reposWithPRs[name] = append(reposWithPRs[name], pr)
		}
	}

	return reposWithPRs, nil
}

// Forks returns the forks the viewer administers, most recently updated first.
func Forks(ctx context.Context) ([]Repo, error) {
	// GraphQL query to get all forks with pagination
	query := `
		query($after: String) {
			viewer {
				repositories(first: 100, after: $after, isFork: true, orderBy: {field: UPDATED_AT, direction: DESC}) {
					nodes {
						nameWithOwner
						updatedAt
						pushedAt
						isArchived
						viewerPermission
						owner {
							login
						}
						parent {
							nameWithOwner
							defaultBranchRef {
								name
							}
						}
						defaultBranchRef {
							name
						}
					}
					pageInfo {
						hasNextPage
						endCursor
					}
				}
			}
		}
	`

	repos, err := viewerNodes[Repo](ctx, query, "repositories")
	if err != nil {
		return nil, fmt.Errorf("error fetching forks: %w", err)
	}

	// GitHub also lists repositories where the viewer is only a collaborator;
	// those are not theirs to delete.
	return slices.DeleteFunc(repos, func(repo Repo) bool {
		return repo.ViewerPermission != "ADMIN"
	}), nil
}
