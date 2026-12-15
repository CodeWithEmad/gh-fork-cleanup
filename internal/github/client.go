// Package github talks to GitHub through the gh CLI.
package github

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cli/go-gh/v2"
)

// Exec runs the gh CLI. Tests replace it with a fake.
var Exec = gh.ExecContext

// ghJSON runs gh and decodes its JSON output into v.
func ghJSON(ctx context.Context, v any, args ...string) error {
	stdout, stderr, err := Exec(ctx, args...)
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
