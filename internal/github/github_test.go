package github

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// fake makes gh answer every call with respond and returns the calls made.
func fake(t *testing.T, respond func(call string) (string, error)) *[]string {
	t.Helper()
	var calls []string
	original := Exec
	t.Cleanup(func() { Exec = original })
	Exec = func(_ context.Context, args ...string) (stdout, stderr bytes.Buffer, err error) {
		call := strings.Join(args, " ")
		calls = append(calls, call)
		out, err := respond(call)
		stdout.WriteString(out)
		if err != nil {
			stderr.WriteString("stderr detail")
		}
		return stdout, stderr, err
	}
	return &calls
}

// pages answers the first call with one page and the call with its cursor with another.
func pages(field, first, second string) func(string) (string, error) {
	page := func(node, cursor, more string) string {
		return `{"data":{"viewer":{"` + field + `":{"nodes":[` + node + `],"pageInfo":{"hasNextPage":` + more + `,"endCursor":"` + cursor + `"}}}}}`
	}
	return func(call string) (string, error) {
		if strings.Contains(call, "after=next") {
			return page(second, "", "false"), nil
		}
		return page(first, "next", "true"), nil
	}
}

func TestForksKeepsOnlyAdministeredOnes(t *testing.T) {
	fake(t, pages("repositories",
		`{"nameWithOwner":"me/a","viewerPermission":"ADMIN"},{"nameWithOwner":"friend/b","viewerPermission":"WRITE"}`,
		`{"nameWithOwner":"me/c","viewerPermission":"ADMIN"}`))

	forks, err := Forks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, fork := range forks {
		names = append(names, fork.NameWithOwner)
	}
	if want := []string{"me/a", "me/c"}; !slices.Equal(names, want) {
		t.Errorf("forks %v, want %v", names, want)
	}
}

func TestPullRequestsAreGroupedByHeadRepository(t *testing.T) {
	fake(t, pages("pullRequests",
		`{"headRepository":{"nameWithOwner":"me/a"},"number":1},{"headRepository":null,"number":2}`,
		`{"headRepository":{"nameWithOwner":"me/a"},"number":3}`))

	prs, err := PullRequests(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 || len(prs["me/a"]) != 2 {
		t.Errorf("got %+v, want two pull requests of me/a only", prs)
	}
}

func repo() Repo {
	r := Repo{NameWithOwner: "me/a", Owner: Owner{Login: "me"}, DefaultBranchRef: Branch{Name: "main"}}
	r.Parent.NameWithOwner = "up/a"
	r.Parent.DefaultBranchRef.Name = "main"
	return r
}

func TestCompareEscapesBranchNames(t *testing.T) {
	calls := fake(t, func(string) (string, error) { return `{"ahead_by":2,"behind_by":3}`, nil })
	r := repo()
	r.DefaultBranchRef.Name = "fix/a#1"

	got, err := Compare(context.Background(), r)
	if err != nil || got.AheadBy != 2 || got.BehindBy != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if want := "api repos/up/a/compare/main...me:fix/a%231"; (*calls)[0] != want {
		t.Errorf("called %q, want %q", (*calls)[0], want)
	}
}

func TestCompareRefusesWhatItCannotCompare(t *testing.T) {
	calls := fake(t, func(string) (string, error) { return `{}`, nil })
	sameOwner, noBranch := repo(), repo()
	sameOwner.Owner.Login = "UP"
	noBranch.DefaultBranchRef.Name = ""

	for _, r := range []Repo{sameOwner, noBranch} {
		if _, err := Compare(context.Background(), r); err == nil {
			t.Errorf("%+v: want an error", r)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("called gh: %v", *calls)
	}
}

func TestUnpushedBranches(t *testing.T) {
	calls := fake(t, func(call string) (string, error) {
		switch {
		case strings.Contains(call, "repos/me/a/branches"):
			return "copied s1\nmain s2\nwip s3\n", nil
		case strings.Contains(call, "repos/up/a/branches"):
			return "main s0\nrelease s1\n", nil
		case strings.HasSuffix(call, "main...me:wip"):
			return `{"ahead_by":4}`, nil
		}
		return `{"ahead_by":0}`, nil
	})

	got, err := UnpushedBranches(context.Background(), repo())
	if err != nil {
		t.Fatal(err)
	}
	if want := []AheadBranch{{Name: "wip", AheadBy: 4}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// "copied" points at a parent branch head, so it is not compared
	if slices.ContainsFunc(*calls, func(c string) bool { return strings.HasSuffix(c, ":copied") }) {
		t.Errorf("compared a branch that is in the parent: %v", *calls)
	}
}

func TestFailuresAreReported(t *testing.T) {
	ctx := context.Background()
	for name, response := range map[string]func(string) (string, error){
		"gh fails":        func(string) (string, error) { return "", errors.New("exit status 1") },
		"unreadable JSON": func(string) (string, error) { return "not json", nil },
	} {
		fake(t, response)
		if _, err := Forks(ctx); err == nil {
			t.Errorf("%s: Forks: want an error", name)
		}
		if _, err := PullRequests(ctx); err == nil {
			t.Errorf("%s: PullRequests: want an error", name)
		}
		if _, err := Compare(ctx, repo()); err == nil {
			t.Errorf("%s: Compare: want an error", name)
		}
	}

	fake(t, func(string) (string, error) { return "", errors.New("exit status 1") })
	if _, err := UnpushedBranches(ctx, repo()); err == nil {
		t.Error("UnpushedBranches: want an error")
	}
	if _, err := UnpushedBranches(ctx, Repo{}); err == nil {
		t.Error("UnpushedBranches without a parent: want an error")
	}
	if err := Delete(ctx, "me/a"); err == nil || !strings.Contains(err.Error(), "stderr detail") {
		t.Errorf("Delete: got %v, want the gh output", err)
	}
}

func TestDeleteNamesTheRepository(t *testing.T) {
	calls := fake(t, func(string) (string, error) { return "", nil })
	if err := Delete(context.Background(), "me/a"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"repo delete me/a --yes"}; !slices.Equal(*calls, want) {
		t.Errorf("called %v, want %v", *calls, want)
	}
}
