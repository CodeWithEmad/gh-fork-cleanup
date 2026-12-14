package cleanup

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/cli/go-gh/v2"
)

// ghExec runs the gh CLI. Tests replace it with a fake.
var ghExec = gh.ExecContext

// ghJSON runs gh and decodes its JSON output into v.
func ghJSON(ctx context.Context, v any, args ...string) error {
	stdout, stderr, err := ghExec(ctx, args...)
	if err != nil {
		return fmt.Errorf("%w\nOutput: %s", err, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), v); err != nil {
		return fmt.Errorf("parsing gh response: %w", err)
	}
	return nil
}

// viewerNodes runs a paginated query on the given connection of the viewer and
// returns the nodes of all its pages. The query must accept an $after cursor.
func viewerNodes[T any](ctx context.Context, query, field string) ([]T, error) {
	var nodes []T
	var cursor string

	for {
		args := []string{"api", "graphql", "-f", "query=" + query}
		if cursor != "" {
			args = append(args, "-f", "after="+cursor)
		}

		var resp struct {
			Data struct {
				Viewer map[string]struct {
					Nodes    []T `json:"nodes"`
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
				} `json:"viewer"`
			} `json:"data"`
		}
		if err := ghJSON(ctx, &resp, args...); err != nil {
			return nil, err
		}

		page := resp.Data.Viewer[field]
		nodes = append(nodes, page.Nodes...)

		if !page.PageInfo.HasNextPage {
			return nodes, nil
		}
		cursor = page.PageInfo.EndCursor
	}
}

// getPullRequests returns the pull requests of the viewer, newest first, by the
// repository holding their branch.
func getPullRequests(ctx context.Context) (map[string][]PullRequestInfo, error) {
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

	prs, err := viewerNodes[PullRequestInfo](ctx, query, "pullRequests")
	if err != nil {
		return nil, fmt.Errorf("error fetching pull requests: %w", err)
	}

	// Map repositories to their PRs
	reposWithPRs := make(map[string][]PullRequestInfo)
	for _, pr := range prs {
		if name := pr.HeadRepository.NameWithOwner; name != "" {
			reposWithPRs[name] = append(reposWithPRs[name], pr)
		}
	}

	return reposWithPRs, nil
}

func getForks(ctx context.Context) ([]Repo, error) {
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

// splitByState groups pull requests by state. Unknown states count as open.
func splitByState(prs []PullRequestInfo) (open, closed, merged []PullRequestInfo) {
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
