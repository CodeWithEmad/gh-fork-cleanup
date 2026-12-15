package cleanup

import (
	"slices"
	"strings"
	"testing"
)

func TestCommitsAheadAreHighlighted(t *testing.T) {
	for ahead, want := range map[int]string{
		2:  "⚠️  Commits: 2 ahead, 0 behind",
		-1: "Could not compare commits",
	} {
		f := &fakeGitHub{
			prPages:   []string{noPRs},
			forkPages: []string{page("", fork("me/a", "ADMIN"))},
			ahead:     map[string]int{"me:main": ahead},
		}
		if out := f.run(t, "n\n"); !strings.Contains(out, want) {
			t.Errorf("ahead=%d: output does not contain %q:\n%s", ahead, want, out)
		}
	}
}

func TestUnpushedBranchesNeedFullYes(t *testing.T) {
	tests := []struct {
		name     string
		branches string
		ahead    map[string]int
		input    string
		want     []string
	}{
		{name: "other branch ahead", branches: "main s1\nwip s2", ahead: map[string]int{"me:wip": 3}, input: "y\ny\n"},
		{name: "confirmed", branches: "main s1\nwip s2", ahead: map[string]int{"me:wip": 3}, input: "y\nyes\n", want: []string{"me/a"}},
		{name: "comparison fails", branches: "wip s2", ahead: map[string]int{"me:wip": -1}, input: "y\ny\n"},
		{name: "special characters are escaped", branches: "fix#1 s2", ahead: map[string]int{"me:fix%231": 1}, input: "y\ny\n"},
		{name: "head exists in parent", branches: "old s1", ahead: map[string]int{"me:old": -1}, input: "y\n", want: []string{"me/a"}},
		{name: "nothing ahead", branches: "main s9", input: "y\n", want: []string{"me/a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitHub{
				prPages:   []string{noPRs},
				forkPages: []string{page("", fork("me/a", "ADMIN"))},
				branches:  map[string]string{"me/a": tt.branches, "up/stream": "main s1"},
				ahead:     tt.ahead,
			}
			f.run(t, tt.input)
			if !slices.Equal(f.deleted, tt.want) {
				t.Errorf("deleted %v, want %v", f.deleted, tt.want)
			}
		})
	}
}

func TestFailedBranchListingNeedsFullYes(t *testing.T) {
	f := oneFork()
	f.fail = "/branches?"
	out := f.run(t, "y\ny\n")
	if len(f.deleted) != 0 || !strings.Contains(out, "could not check for unpushed commits") {
		t.Errorf("deleted %v, output:\n%s", f.deleted, out)
	}
}

func TestUnavailableParentNeedsFullYes(t *testing.T) {
	f := oneFork()
	f.forkPages = []string{page("", `{"nameWithOwner":"me/a","viewerPermission":"ADMIN","isArchived":true,"parent":null}`)}
	out := f.run(t, "y\ny\n")
	for _, want := range []string{"archived", "Could not compare commits", "parent repository is not available"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
	if len(f.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", f.deleted)
	}
}

// "owner:branch" would address the parent itself and report nothing ahead.
func TestSameOwnerAsParentNeedsFullYes(t *testing.T) {
	f := oneFork()
	f.forkPages = []string{page("", fork("up/a", "ADMIN"))}
	f.branches = map[string]string{"up/a": "wip s2", "up/stream": "main s1"}
	f.run(t, "y\ny\n")
	if len(f.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", f.deleted)
	}
}
