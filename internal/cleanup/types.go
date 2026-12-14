package cleanup

// Owner is the account that owns a repository.
type Owner struct {
	Login string `json:"login"`
}

// Branch is a Git branch of a repository.
type Branch struct {
	Name string `json:"name"`
}

// Repo is a forked repository.
type Repo struct {
	Owner            Owner  `json:"owner"`
	NameWithOwner    string `json:"nameWithOwner"`
	ViewerPermission string `json:"viewerPermission"`
	IsArchived       bool   `json:"isArchived"`
	UpdatedAt        string `json:"updatedAt"`
	PushedAt         string `json:"pushedAt"`
	Parent           struct {
		NameWithOwner    string `json:"nameWithOwner"`
		DefaultBranchRef Branch `json:"defaultBranchRef"`
	} `json:"parent"`
	DefaultBranchRef Branch `json:"defaultBranchRef"`
}

// PullRequestInfo is a pull request authored by the viewer.
type PullRequestInfo struct {
	HeadRepository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"headRepository"`
	Number int    `json:"number"`
	State  string `json:"state"` // OPEN, CLOSED or MERGED
	Title  string `json:"title"`
	URL    string `json:"url"`
}

// CommitComparison is how far a fork's default branch is from its parent's.
type CommitComparison struct {
	AheadBy  int `json:"ahead_by"`
	BehindBy int `json:"behind_by"`
}
