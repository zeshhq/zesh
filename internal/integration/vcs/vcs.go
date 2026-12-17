package vcs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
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

// ConnectionStatus reports the live health and identity of the configured VCS integration.
type ConnectionStatus struct {
	Connected    bool   `json:"connected"`
	Method       string `json:"method,omitempty"`
	AccountLogin string `json:"account_login,omitempty"`
	AccountType  string `json:"account_type,omitempty"`
	AvatarURL    string `json:"avatar_url,omitempty"`
	AppSlug      string `json:"app_slug,omitempty"`
	InstallURL   string `json:"install_url,omitempty"`
	RepoCount    int    `json:"repo_count"`
	Error        string `json:"error,omitempty"`
}

// Repository describes an accessible remote repository returned by VCS discovery.
type Repository struct {
	FullName      string    `json:"full_name"`
	Name          string    `json:"name"`
	Owner         string    `json:"owner"`
	Description   string    `json:"description,omitempty"`
	Private       bool      `json:"private"`
	DefaultBranch string    `json:"default_branch"`
	Language      string    `json:"language,omitempty"`
	HTMLURL       string    `json:"html_url"`
	OpenIssues    int       `json:"open_issues"`
	PushedAt      time.Time `json:"pushed_at,omitempty"`
}

// Branch describes a git branch on a remote repository.
type Branch struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	IsDefault bool   `json:"is_default"`
}

// Issue describes an open issue on a remote repository.
type Issue struct {
	Number  int      `json:"number"`
	Title   string   `json:"title"`
	Body    string   `json:"body,omitempty"`
	HTMLURL string   `json:"html_url"`
	State   string   `json:"state"`
	Author  string   `json:"author,omitempty"`
	Labels  []string `json:"labels,omitempty"`
}

// ManifestAppCredentials holds the credentials returned by GitHub's App Manifest conversion API.
type ManifestAppCredentials struct {
	AppID         int64
	Slug          string
	Name          string
	PEM           string
	WebhookSecret string
	HTMLURL       string
}

// DiscoveryProvider abstracts live VCS account verification and resource discovery.
type DiscoveryProvider interface {
	CheckConnection(ctx context.Context) (*ConnectionStatus, error)
	ListRepositories(ctx context.Context, query string) ([]Repository, error)
	ListBranches(ctx context.Context, repoFullName string) ([]Branch, error)
	ListIssues(ctx context.Context, repoFullName, query string) ([]Issue, error)
	CompleteAppManifest(ctx context.Context, code string) (*ManifestAppCredentials, error)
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
