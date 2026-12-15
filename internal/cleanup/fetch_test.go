package cleanup

import (
	"slices"
	"strings"
	"testing"
)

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
	got := cleanup(t, noPRs, pages, "2\n", "force")
	if want := []string{"me/b", "org/c"}; !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

func TestOpenPRsBeyondFirstPageStillProtect(t *testing.T) {
	f := &fakeGitHub{
		prPages:   []string{prPage("c1", openPR("me/other")), prPage("", openPR("me/a"))},
		forkPages: []string{page("", fork("me/a", "ADMIN"))},
	}
	f.run(t, "y\ny\n")
	if len(f.deleted) != 0 {
		t.Errorf("deleted %v, want nothing without a full yes", f.deleted)
	}
}

func TestFetchFailuresDeleteNothing(t *testing.T) {
	badJSON := oneFork()
	badJSON.prPages = []string{"not json"}

	for name, f := range map[string]*fakeGitHub{
		"pull requests":   {fail: "pullRequests("},
		"forks":           {prPages: []string{noPRs}, fail: "repositories("},
		"unreadable JSON": badJSON,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.execute(t, strings.NewReader("1\n"), "force"); err == nil {
				t.Error("want an error")
			}
			if len(f.deleted) != 0 {
				t.Errorf("deleted %v, want nothing", f.deleted)
			}
		})
	}
}
