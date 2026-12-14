package cleanup

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestSort(t *testing.T) {
	pushed := func(name, at string) string {
		return strings.Replace(fork(name, "ADMIN"), "{", `{"pushedAt":"`+at+`",`, 1)
	}
	// Listed as GitHub returns them: most recently updated first
	forks := page("", pushed("me/a", "2024"), pushed("me/b", "2026"), pushed("me/c", "2025"))

	for flags, want := range map[string][]string{
		"sort=updated":         {"me/a", "me/b", "me/c"},
		"sort=updated reverse": {"me/c", "me/b", "me/a"},
		"sort=pushed":          {"me/b", "me/c", "me/a"},
		"sort=prs":             {"me/c", "me/a", "me/b"},
	} {
		f := &fakeGitHub{prPages: []string{prPage("", openPR("me/c"))}, forkPages: []string{forks}}
		f.run(t, "y\ny\ny\n", append(strings.Fields(flags), "skip-confirmation")...)
		if !slices.Equal(f.deleted, want) {
			t.Errorf("%s: order %v, want %v", flags, f.deleted, want)
		}
	}
}

func TestSortRandomKeepsEveryFork(t *testing.T) {
	pages := []string{page("", fork("me/a", "ADMIN"), fork("me/b", "ADMIN"))}
	got := cleanup(t, noPRs, pages, "y\ny\n", "sort=random")
	slices.Sort(got)
	if want := []string{"me/a", "me/b"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

func TestUnknownSortOrderFails(t *testing.T) {
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--sort=size"})
	if err := cmd.ExecuteContext(context.Background()); err == nil {
		t.Error("want an error for an unknown sort order")
	}
}
