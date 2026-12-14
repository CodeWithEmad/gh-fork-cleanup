package cleanup

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"strings"
)

// sortOrders are the values accepted by --sort.
var sortOrders = []string{"updated", "pushed", "prs", "random"}

// sortForks orders forks by one of sortOrders. They arrive most recently
// updated first, which is also how ties are ordered.
func sortForks(forks []Repo, prs map[string][]PullRequestInfo, order string) {
	openPRs := func(fork Repo) int {
		open, _, _ := splitByState(prs[fork.NameWithOwner])
		return len(open)
	}

	switch order {
	case "pushed": // most recently pushed first
		slices.SortStableFunc(forks, func(a, b Repo) int { return strings.Compare(b.PushedAt, a.PushedAt) })
	case "prs": // most open pull requests first
		slices.SortStableFunc(forks, func(a, b Repo) int { return cmp.Compare(openPRs(b), openPRs(a)) })
	case "random":
		rand.Shuffle(len(forks), func(i, j int) { forks[i], forks[j] = forks[j], forks[i] })
	}
}
