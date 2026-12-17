package github

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	gogithub "github.com/google/go-github/v68/github"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
)

const (
	maxDiscoveryPages = 3
	discoveryPerPage  = 100
)

var _ vcs.DiscoveryProvider = (*Client)(nil)

// CheckConnection verifies the currently configured GitHub App or PAT credential
// and returns the authenticated identity and accessible repository count.
func (c *Client) CheckConnection(ctx context.Context) (*vcs.ConnectionStatus, error) {
	cred, err := c.resolver.ResolveOrgGitHub(ctx)
	if err != nil {
		if errors.Is(err, credential.ErrCredentialNotFound) {
			return &vcs.ConnectionStatus{Connected: false}, nil
		}
		return &vcs.ConnectionStatus{
			Connected: false,
			Error:     err.Error(),
		}, nil
	}

	switch cred.Method {
	case credential.GitHubAuthPAT:
		return c.checkPATConnection(ctx, cred.Token)
	case credential.GitHubAuthApp:
		return c.checkAppConnection(ctx, cred)
	default:
		return &vcs.ConnectionStatus{
			Connected: false,
			Error:     fmt.Sprintf("unsupported GitHub auth method: %s", cred.Method),
		}, nil
	}
}

func (c *Client) checkPATConnection(ctx context.Context, token string) (*vcs.ConnectionStatus, error) {
	gh, err := c.newRawClient(token)
	if err != nil {
		return nil, err
	}

	user, _, err := gh.Users.Get(ctx, "")
	if err != nil {
		return &vcs.ConnectionStatus{
			Connected: false,
			Method:    credential.ProviderGitHubPAT,
			Error:     fmt.Sprintf("GitHub token verification failed: %v", err),
		}, nil
	}

	repos, _, err := gh.Repositories.ListByAuthenticatedUser(ctx, &gogithub.RepositoryListByAuthenticatedUserOptions{
		Affiliation: "owner,collaborator,organization_member",
		Sort:        "pushed",
		Direction:   "desc",
		ListOptions: gogithub.ListOptions{PerPage: discoveryPerPage},
	})
	if err != nil {
		return &vcs.ConnectionStatus{
			Connected:    true,
			Method:       credential.ProviderGitHubPAT,
			AccountLogin: user.GetLogin(),
			AccountType:  user.GetType(),
			AvatarURL:    user.GetAvatarURL(),
			Error:        fmt.Sprintf("connected as %s, but repository listing failed: %v", user.GetLogin(), err),
		}, nil
	}

	return &vcs.ConnectionStatus{
		Connected:    true,
		Method:       credential.ProviderGitHubPAT,
		AccountLogin: user.GetLogin(),
		AccountType:  user.GetType(),
		AvatarURL:    user.GetAvatarURL(),
		RepoCount:    len(repos),
	}, nil
}

func (c *Client) checkAppConnection(ctx context.Context, cred *credential.GitHubCredential) (*vcs.ConnectionStatus, error) {
	privKey, err := ParseRSAPrivateKey(cred.PrivateKeyPEM)
	if err != nil {
		return &vcs.ConnectionStatus{
			Connected: false,
			Method:    credential.ProviderGitHubApp,
			Error:     fmt.Sprintf("invalid GitHub App private key: %v", err),
		}, nil
	}

	jwtToken, err := SignAppJWT(cred.AppID, privKey, c.now())
	if err != nil {
		return &vcs.ConnectionStatus{
			Connected: false,
			Method:    credential.ProviderGitHubApp,
			Error:     fmt.Sprintf("failed to sign GitHub App JWT: %v", err),
		}, nil
	}

	appClient, err := c.newRawClient(jwtToken)
	if err != nil {
		return nil, err
	}

	status := &vcs.ConnectionStatus{
		Method: credential.ProviderGitHubApp,
	}

	if appInfo, _, err := appClient.Apps.Get(ctx, ""); err == nil && appInfo != nil {
		status.AppSlug = appInfo.GetSlug()
		if status.AppSlug != "" {
			status.InstallURL = fmt.Sprintf("%s/apps/%s/installations/new", c.cloneHost, status.AppSlug)
		}
	}

	if inst, _, err := appClient.Apps.GetInstallation(ctx, cred.InstallationID); err == nil && inst != nil {
		if acct := inst.GetAccount(); acct != nil {
			status.AccountLogin = acct.GetLogin()
			status.AccountType = acct.GetType()
			status.AvatarURL = acct.GetAvatarURL()
		}
		if htmlURL := inst.GetHTMLURL(); htmlURL != "" {
			status.InstallURL = htmlURL
		}
	}

	instToken, err := c.resolveAppToken(ctx, cred)
	if err != nil {
		status.Connected = false
		status.Error = fmt.Sprintf("GitHub App installation auth failed: %v", err)
		return status, nil
	}

	gh, err := c.newRawClient(instToken)
	if err != nil {
		return nil, err
	}

	listRes, _, err := gh.Apps.ListRepos(ctx, &gogithub.ListOptions{PerPage: discoveryPerPage})
	if err != nil {
		status.Connected = false
		status.Error = fmt.Sprintf("failed to list installation repositories: %v", err)
		return status, nil
	}

	status.Connected = true
	if listRes.TotalCount != nil {
		status.RepoCount = *listRes.TotalCount
	} else {
		status.RepoCount = len(listRes.Repositories)
	}
	return status, nil
}

// ListRepositories discovers all repositories accessible to the configured GitHub App or PAT.
func (c *Client) ListRepositories(ctx context.Context, query string) ([]vcs.Repository, error) {
	cred, err := c.resolver.ResolveOrgGitHub(ctx)
	if err != nil {
		return nil, err
	}

	var ghRepos []*gogithub.Repository
	switch cred.Method {
	case credential.GitHubAuthApp:
		token, err := c.resolveAppToken(ctx, cred)
		if err != nil {
			return nil, err
		}
		gh, err := c.newRawClient(token)
		if err != nil {
			return nil, err
		}
		for page := 1; page <= maxDiscoveryPages; page++ {
			res, resp, err := gh.Apps.ListRepos(ctx, &gogithub.ListOptions{
				Page:    page,
				PerPage: discoveryPerPage,
			})
			if err != nil {
				return nil, fmt.Errorf("github: list installation repositories: %w", err)
			}
			ghRepos = append(ghRepos, res.Repositories...)
			if resp == nil || resp.NextPage == 0 {
				break
			}
		}
	case credential.GitHubAuthPAT:
		gh, err := c.newRawClient(cred.Token)
		if err != nil {
			return nil, err
		}
		for page := 1; page <= maxDiscoveryPages; page++ {
			repos, resp, err := gh.Repositories.ListByAuthenticatedUser(ctx, &gogithub.RepositoryListByAuthenticatedUserOptions{
				Affiliation: "owner,collaborator,organization_member",
				Sort:        "pushed",
				Direction:   "desc",
				ListOptions: gogithub.ListOptions{
					Page:    page,
					PerPage: discoveryPerPage,
				},
			})
			if err != nil {
				return nil, fmt.Errorf("github: list user repositories: %w", err)
			}
			ghRepos = append(ghRepos, repos...)
			if resp == nil || resp.NextPage == 0 {
				break
			}
		}
	default:
		return nil, fmt.Errorf("github: unsupported auth method %q", cred.Method)
	}

	needle := strings.ToLower(strings.TrimSpace(query))
	out := make([]vcs.Repository, 0, len(ghRepos))
	for _, r := range ghRepos {
		if r == nil || r.GetArchived() {
			continue
		}
		fullName := r.GetFullName()
		desc := r.GetDescription()
		if needle != "" &&
			!strings.Contains(strings.ToLower(fullName), needle) &&
			!strings.Contains(strings.ToLower(desc), needle) {
			continue
		}
		var owner string
		if r.Owner != nil {
			owner = r.Owner.GetLogin()
		}
		out = append(out, vcs.Repository{
			FullName:      fullName,
			Name:          r.GetName(),
			Owner:         owner,
			Description:   desc,
			Private:       r.GetPrivate(),
			DefaultBranch: r.GetDefaultBranch(),
			Language:      r.GetLanguage(),
			HTMLURL:       r.GetHTMLURL(),
			OpenIssues:    r.GetOpenIssuesCount(),
			PushedAt:      r.GetPushedAt().Time,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].PushedAt.After(out[j].PushedAt)
	})

	return out, nil
}

// ListBranches lists branches for a repository, placing the default branch first.
func (c *Client) ListBranches(ctx context.Context, repoFullName string) ([]vcs.Branch, error) {
	owner, repo, err := vcs.SplitRepoFullName(repoFullName)
	if err != nil {
		return nil, err
	}

	gh, err := c.newAuthedClient(ctx)
	if err != nil {
		return nil, err
	}

	defaultBranch := ""
	if repoInfo, _, err := gh.Repositories.Get(ctx, owner, repo); err == nil && repoInfo != nil {
		defaultBranch = repoInfo.GetDefaultBranch()
	}

	ghBranches, _, err := gh.Repositories.ListBranches(ctx, owner, repo, &gogithub.BranchListOptions{
		ListOptions: gogithub.ListOptions{PerPage: discoveryPerPage},
	})
	if err != nil {
		return nil, fmt.Errorf("github: list branches for %s/%s: %w", owner, repo, err)
	}

	out := make([]vcs.Branch, 0, len(ghBranches))
	for _, b := range ghBranches {
		if b == nil {
			continue
		}
		name := b.GetName()
		out = append(out, vcs.Branch{
			Name:      name,
			Protected: b.GetProtected(),
			IsDefault: defaultBranch != "" && name == defaultBranch,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		return out[i].Name < out[j].Name
	})

	return out, nil
}

// ListIssues lists open issues (excluding pull requests) for a repository.
func (c *Client) ListIssues(ctx context.Context, repoFullName, query string) ([]vcs.Issue, error) {
	owner, repo, err := vcs.SplitRepoFullName(repoFullName)
	if err != nil {
		return nil, err
	}

	gh, err := c.newAuthedClient(ctx)
	if err != nil {
		return nil, err
	}

	ghIssues, _, err := gh.Issues.ListByRepo(ctx, owner, repo, &gogithub.IssueListByRepoOptions{
		State:       "open",
		Sort:        "updated",
		Direction:   "desc",
		ListOptions: gogithub.ListOptions{PerPage: 50},
	})
	if err != nil {
		return nil, fmt.Errorf("github: list issues for %s/%s: %w", owner, repo, err)
	}

	needle := strings.ToLower(strings.TrimSpace(query))
	out := make([]vcs.Issue, 0, len(ghIssues))
	for _, iss := range ghIssues {
		if iss == nil || iss.IsPullRequest() {
			continue
		}
		labels := make([]string, 0, len(iss.Labels))
		for _, lbl := range iss.Labels {
			if lbl != nil && lbl.GetName() != "" {
				labels = append(labels, lbl.GetName())
			}
		}

		if needle != "" {
			numStr := "#" + strconv.Itoa(iss.GetNumber())
			matched := strings.Contains(strings.ToLower(iss.GetTitle()), needle) ||
				strings.Contains(numStr, needle) ||
				strings.Contains(strconv.Itoa(iss.GetNumber()), needle)
			if !matched {
				for _, l := range labels {
					if strings.Contains(strings.ToLower(l), needle) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}

		var author string
		if iss.User != nil {
			author = iss.User.GetLogin()
		}

		out = append(out, vcs.Issue{
			Number:  iss.GetNumber(),
			Title:   iss.GetTitle(),
			Body:    iss.GetBody(),
			HTMLURL: iss.GetHTMLURL(),
			State:   iss.GetState(),
			Author:  author,
			Labels:  labels,
		})
	}

	return out, nil
}

// CompleteAppManifest exchanges a temporary GitHub App Manifest code for app credentials.
func (c *Client) CompleteAppManifest(ctx context.Context, code string) (*vcs.ManifestAppCredentials, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, fmt.Errorf("github: manifest code cannot be empty")
	}

	gh := gogithub.NewClient(c.httpClient)
	if c.baseURL != "" {
		normalized := strings.TrimRight(c.baseURL, "/") + "/"
		parsed, err := gh.BaseURL.Parse(normalized)
		if err != nil {
			return nil, fmt.Errorf("github: parse base URL %q: %w", c.baseURL, err)
		}
		gh.BaseURL = parsed
	}

	cfg, _, err := gh.Apps.CompleteAppManifest(ctx, trimmed)
	if err != nil {
		return nil, fmt.Errorf("github: complete app manifest: %w", err)
	}
	if cfg == nil || cfg.GetID() == 0 || cfg.GetPEM() == "" {
		return nil, fmt.Errorf("github: incomplete app manifest response")
	}

	return &vcs.ManifestAppCredentials{
		AppID:         cfg.GetID(),
		Slug:          cfg.GetSlug(),
		Name:          cfg.GetName(),
		PEM:           cfg.GetPEM(),
		WebhookSecret: cfg.GetWebhookSecret(),
		HTMLURL:       cfg.GetHTMLURL(),
	}, nil
}
