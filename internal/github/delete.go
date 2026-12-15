package github

import (
	"context"
	"fmt"
)

// Delete deletes a repository.
func Delete(ctx context.Context, repo string) error {
	_, stderr, err := Exec(ctx, "repo", "delete", repo, "--yes")
	if err != nil {
		return fmt.Errorf("%w %s", err, stderr.String())
	}
	return nil
}
