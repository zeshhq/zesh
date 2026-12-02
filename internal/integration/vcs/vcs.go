package vcs

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidRepo      = errors.New("vcs: repository must be in owner/repo format")
	ErrInvalidPRRequest = errors.New("vcs: invalid pull request parameters")
	ErrFileIsNotRegular = errors.New("vcs: target path is not a regular file")
)

// CloneAuth carries short-lived or scoped HTTPS authentication material for cloning and pushing.
type CloneAuth struct {
	CloneURL string
	Username string
	Token    string
}

// PRRequest defines the inputs required to open a pull request.
type PRRequest struct {
	RepoFullName string
	Title        string
	Body         string
	HeadBranch   string
	BaseBranch   string
	Draft        bool
	IssueNumber  int
}

// PRDetails captures metadata returned after creating a pull request.
type PRDetails struct {
	Number  int    `json:"number"`
	URL     string `json:"url"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
	Draft   bool   `json:"draft"`
}

// Provider abstracts remote version-control operations (e.g., GitHub).
type Provider interface {
	ID() string
	GetCloneAuth(ctx context.Context, repoFullName string) (CloneAuth, error)
	CreatePullRequest(ctx context.Context, req PRRequest) (*PRDetails, error)
	GetFileContents(ctx context.Context, repoFullName, ref, path string) ([]byte, error)
}

// SplitRepoFullName validates and splits an "owner/repo" slug.
func SplitRepoFullName(fullName string) (owner, repo string, err error) {
	trimmed := strings.TrimSpace(fullName)
	trimmed = strings.TrimSuffix(trimmed, ".git")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("%w: %q", ErrInvalidRepo, fullName)
	}
	return parts[0], parts[1], nil
}
