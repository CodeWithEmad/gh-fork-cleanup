// Command gh-fork-cleanup is a GitHub CLI extension that cleans up forks.
package main

import (
	"context"
	"os"

	"github.com/CodeWithEmad/gh-fork-cleanup/internal/cleanup"
)

func main() {
	os.Exit(cleanup.Run(context.Background()))
}
