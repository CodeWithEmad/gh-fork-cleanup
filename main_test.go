package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func fork(name, permission string) string {
	owner, _, _ := strings.Cut(name, "/")
	return `{"nameWithOwner":"` + name + `","viewerPermission":"` + permission + `",
		"owner":{"login":"` + owner + `"},
		"parent":{"nameWithOwner":"up/stream","defaultBranchRef":{"name":"main"}},
		"defaultBranchRef":{"name":"main"}}`
}

func page(next string, forks ...string) string {
	hasNext := "false"
	if next != "" {
		hasNext = "true"
	}
	return `{"data":{"viewer":{"repositories":{"nodes":[` + strings.Join(forks, ",") +
		`],"pageInfo":{"hasNextPage":` + hasNext + `,"endCursor":"` + next + `"}}}}}`
}

const noPRs = `{"data":{"viewer":{"pullRequests":{"nodes":[]}}}}`

func openPR(repo string) string {
	return `{"data":{"viewer":{"pullRequests":{"nodes":[{"headRepository":{"nameWithOwner":"` + repo + `"},"number":1}]}}}}`
}

// cleanup drives cleanupForks against a fake gh and returns the repositories it deleted.
// The fake never reaches GitHub.
func cleanup(t *testing.T, prs string, pages []string, input string, flags ...string) []string {
	t.Helper()
	var deleted []string
	next := 0

	real := ghExec
	t.Cleanup(func() { ghExec = real })
	ghExec = func(_ context.Context, args ...string) (stdout, stderr bytes.Buffer, err error) {
		all := strings.Join(args, " ")
		switch {
		case args[0] == "repo" && args[1] == "delete":
			deleted = append(deleted, args[2])
		case strings.Contains(all, "pullRequests"):
			stdout.WriteString(prs)
		case strings.Contains(all, "repositories("):
			stdout.WriteString(pages[next])
			next++
		case strings.Contains(all, "/compare/"):
			stdout.WriteString(`{"ahead_by":0,"behind_by":0}`)
		default:
			err = errors.New("unexpected gh call: " + all)
			t.Error(err)
		}
		return
	}

	cmd := &cobra.Command{}
	cmd.Flags().Bool("force", false, "")
	cmd.Flags().Bool("skip-confirmation", false, "")
	for _, f := range flags {
		if err := cmd.Flags().Set(f, "true"); err != nil {
			t.Fatal(err)
		}
	}
	cmd.SetContext(context.Background())
	cmd.SetIn(strings.NewReader(input))
	if err := cleanupForks(cmd, nil); err != nil {
		t.Fatal(err)
	}
	return deleted
}

func TestDeletionPrompts(t *testing.T) {
	one := []string{page("", fork("me/a", "ADMIN"))}
	tests := []struct {
		name  string
		prs   string
		input string
		flags []string
		want  []string
	}{
		{name: "default is no", prs: noPRs, input: "\n"},
		{name: "closed input deletes nothing", prs: noPRs, input: ""},
		{name: "n skips", prs: noPRs, input: "n\n"},
		{name: "y deletes with full name", prs: noPRs, input: "y\n", want: []string{"me/a"}},
		{name: "open PR needs a full yes", prs: openPR("me/a"), input: "y\ny\n"},
		{name: "open PR confirmed", prs: openPR("me/a"), input: "y\nyes\n", want: []string{"me/a"}},
		{name: "skip-confirmation", prs: openPR("me/a"), input: "y\n", flags: []string{"skip-confirmation"}, want: []string{"me/a"}},
		{name: "force", prs: openPR("me/a"), flags: []string{"force"}, want: []string{"me/a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanup(t, tt.prs, one, tt.input, tt.flags...); !slices.Equal(got, tt.want) {
				t.Errorf("deleted %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAllPagesAreOffered(t *testing.T) {
	pages := []string{page("c1", fork("me/a", "ADMIN")), page("", fork("me/b", "ADMIN"))}
	got := cleanup(t, noPRs, pages, "y\ny\n")
	if want := []string{"me/a", "me/b"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

// Issue #26: GitHub also lists forks where the viewer is only a collaborator.
func TestForksWithoutAdminAreNotOffered(t *testing.T) {
	pages := []string{page("", fork("friend/a", "WRITE"), fork("me/b", "ADMIN"), fork("org/c", "ADMIN"))}
	got := cleanup(t, noPRs, pages, "", "force")
	if want := []string{"me/b", "org/c"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

func TestOpenInBrowserAsksAgain(t *testing.T) {
	var opened []string
	real := openURL
	t.Cleanup(func() { openURL = real })
	openURL = func(_ context.Context, url string) error {
		opened = append(opened, url)
		return nil
	}

	got := cleanup(t, noPRs, []string{page("", fork("me/a", "ADMIN"))}, "o\ny\n")
	if want := []string{"me/a"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
	if want := []string{"https://github.com/me/a"}; !slices.Equal(opened, want) {
		t.Errorf("opened %v, want %v", opened, want)
	}
}
