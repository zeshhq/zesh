package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	gogithub "github.com/google/go-github/v68/github"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
)

const (
	defaultGitHubHost  = "https://github.com"
	gitHTTPSUsername   = "x-access-token"
	tokenRefreshMargin = 2 * time.Minute
	defaultHTTPTimeout = 30 * time.Second
)

type cachedAppToken struct {
	appID          int64
	installationID int64
	token          string
	expiresAt      time.Time
}

// Option configures optional runtime settings on Client.
type Option func(*Client)

// WithBaseURL overrides the GitHub REST API base URL (e.g. for GHE or test servers).
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.baseURL = baseURL
	}
}

// WithCloneHost overrides the HTTPS Git host prefix (defaults to https://github.com).
func WithCloneHost(cloneHost string) Option {
	return func(c *Client) {
		c.cloneHost = strings.TrimRight(cloneHost, "/")
	}
}

// WithHTTPClient provides a custom HTTP client for GitHub API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithClock overrides time.Now for deterministic JWT and cache expiry testing.
func WithClock(now func() time.Time) Option {
	return func(c *Client) {
		if now != nil {
			c.now = now
		}
	}
}

// Client implements vcs.Provider for GitHub using organization-level credentials
// (both GitHub App installation tokens and organization PATs).
type Client struct {
	resolver   credential.Resolver
	httpClient *http.Client
	baseURL    string
	cloneHost  string
	now        func() time.Time

	mu    sync.Mutex
	cache *cachedAppToken
}

var _ vcs.Provider = (*Client)(nil)

// NewClient constructs a GitHub VCS provider backed by the given credential resolver.
func NewClient(resolver credential.Resolver, opts ...Option) *Client {
	if resolver == nil {
		panic("github: credential resolver cannot be nil")
	}

	c := &Client{
		resolver:   resolver,
		httpClient: &http.Client{Timeout: defaultHTTPTimeout},
		cloneHost:  defaultGitHubHost,
		now:        time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// ID returns the provider identifier.
func (c *Client) ID() string {
	return "github"
}

// GetCloneAuth resolves the active organization GitHub token and formats HTTPS clone credentials.
func (c *Client) GetCloneAuth(ctx context.Context, repoFullName string) (vcs.CloneAuth, error) {
	owner, repo, err := vcs.SplitRepoFullName(repoFullName)
	if err != nil {
		return vcs.CloneAuth{}, err
	}

	token, err := c.resolveToken(ctx)
	if err != nil {
		return vcs.CloneAuth{}, err
	}

	return vcs.CloneAuth{
		CloneURL: fmt.Sprintf("%s/%s/%s.git", c.cloneHost, owner, repo),
		Username: gitHTTPSUsername,
		Token:    token,
	}, nil
}

// CreatePullRequest opens a pull request (or draft PR) on GitHub and optionally links an issue.
func (c *Client) CreatePullRequest(ctx context.Context, req vcs.PRRequest) (*vcs.PRDetails, error) {
	owner, repo, err := vcs.SplitRepoFullName(req.RepoFullName)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Title) == "" {
		return nil, fmt.Errorf("%w: title cannot be empty", vcs.ErrInvalidPRRequest)
	}
	if strings.TrimSpace(req.HeadBranch) == "" {
		return nil, fmt.Errorf("%w: head branch cannot be empty", vcs.ErrInvalidPRRequest)
	}

	gh, err := c.newAuthedClient(ctx)
	if err != nil {
		return nil, err
	}

	baseBranch := strings.TrimSpace(req.BaseBranch)
	if baseBranch == "" {
		repoInfo, _, err := gh.Repositories.Get(ctx, owner, repo)
		if err != nil {
			return nil, fmt.Errorf("github: fetch repository %s/%s: %w", owner, repo, err)
		}
		baseBranch = repoInfo.GetDefaultBranch()
		if baseBranch == "" {
			baseBranch = "main"
		}
	}

	body := formatPRBody(req.Body, req.IssueNumber)
	draft := req.Draft

	pr, _, err := gh.PullRequests.Create(ctx, owner, repo, &gogithub.NewPullRequest{
		Title: gogithub.String(req.Title),
		Head:  gogithub.String(req.HeadBranch),
		Base:  gogithub.String(baseBranch),
		Body:  gogithub.String(body),
		Draft: &draft,
	})
	if err != nil {
		return nil, fmt.Errorf("github: create pull request on %s/%s: %w", owner, repo, err)
	}

	return &vcs.PRDetails{
		Number:  pr.GetNumber(),
		URL:     pr.GetURL(),
		HTMLURL: pr.GetHTMLURL(),
		State:   pr.GetState(),
		Draft:   pr.GetDraft(),
	}, nil
}

// GetFileContents fetches and decodes a file from a GitHub repository at the given ref.
func (c *Client) GetFileContents(ctx context.Context, repoFullName, ref, path string) ([]byte, error) {
	owner, repo, err := vcs.SplitRepoFullName(repoFullName)
	if err != nil {
		return nil, err
	}

	gh, err := c.newAuthedClient(ctx)
	if err != nil {
		return nil, err
	}

	var opts *gogithub.RepositoryContentGetOptions
	if ref != "" {
		opts = &gogithub.RepositoryContentGetOptions{Ref: ref}
	}

	fileContent, _, _, err := gh.Repositories.GetContents(ctx, owner, repo, path, opts)
	if err != nil {
		return nil, fmt.Errorf("github: get contents %s/%s:%s: %w", owner, repo, path, err)
	}
	if fileContent == nil {
		return nil, fmt.Errorf("%w: %s", vcs.ErrFileIsNotRegular, path)
	}

	decoded, err := fileContent.GetContent()
	if err != nil {
		return nil, fmt.Errorf("github: decode file contents %s: %w", path, err)
	}
	return []byte(decoded), nil
}

func (c *Client) newAuthedClient(ctx context.Context) (*gogithub.Client, error) {
	token, err := c.resolveToken(ctx)
	if err != nil {
		return nil, err
	}
	return c.newRawClient(token)
}

func (c *Client) newRawClient(token string) (*gogithub.Client, error) {
	gh := gogithub.NewClient(c.httpClient).WithAuthToken(token)
	if c.baseURL != "" {
		normalized := strings.TrimRight(c.baseURL, "/") + "/"
		parsed, err := url.Parse(normalized)
		if err != nil {
			return nil, fmt.Errorf("github: parse base URL %q: %w", c.baseURL, err)
		}
		gh.BaseURL = parsed
	}
	return gh, nil
}

func (c *Client) resolveToken(ctx context.Context) (string, error) {
	cred, err := c.resolver.ResolveOrgGitHub(ctx)
	if err != nil {
		return "", err
	}

	switch cred.Method {
	case credential.GitHubAuthPAT:
		return cred.Token, nil
	case credential.GitHubAuthApp:
		return c.resolveAppToken(ctx, cred)
	default:
		return "", fmt.Errorf("github: unsupported auth method %q", cred.Method)
	}
}

func (c *Client) resolveAppToken(ctx context.Context, cred *credential.GitHubCredential) (string, error) {
	now := c.now()

	c.mu.Lock()
	if c.cache != nil &&
		c.cache.appID == cred.AppID &&
		c.cache.installationID == cred.InstallationID &&
		now.Add(tokenRefreshMargin).Before(c.cache.expiresAt) {
		tok := c.cache.token
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()

	privKey, err := ParseRSAPrivateKey(cred.PrivateKeyPEM)
	if err != nil {
		return "", err
	}

	jwtToken, err := SignAppJWT(cred.AppID, privKey, now)
	if err != nil {
		return "", err
	}

	appClient, err := c.newRawClient(jwtToken)
	if err != nil {
		return "", err
	}

	instToken, _, err := appClient.Apps.CreateInstallationToken(ctx, cred.InstallationID, nil)
	if err != nil {
		return "", fmt.Errorf("github: create installation token for %d: %w", cred.InstallationID, err)
	}

	token := instToken.GetToken()
	if token == "" {
		return "", fmt.Errorf("github: empty installation token returned")
	}

	expiresAt := instToken.GetExpiresAt().Time
	if expiresAt.IsZero() {
		expiresAt = now.Add(time.Hour)
	}

	c.mu.Lock()
	c.cache = &cachedAppToken{
		appID:          cred.AppID,
		installationID: cred.InstallationID,
		token:          token,
		expiresAt:      expiresAt,
	}
	c.mu.Unlock()

	return token, nil
}

func formatPRBody(body string, issueNumber int) string {
	trimmed := strings.TrimSpace(body)
	if issueNumber <= 0 {
		return trimmed
	}

	ref := fmt.Sprintf("#%d", issueNumber)
	if strings.Contains(trimmed, ref) {
		return trimmed
	}

	if trimmed == "" {
		return fmt.Sprintf("Closes %s", ref)
	}
	return fmt.Sprintf("%s\n\nCloses %s", trimmed, ref)
}
