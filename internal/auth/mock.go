package auth

import "context"

// MockGitHubClient is a deterministic test double for GitHubClient.
type MockGitHubClient struct {
	IsConfigured        bool
	AuthURL             string
	ExchangeProfileFunc func(ctx context.Context, code string) (*GitHubProfile, error)
}

var _ GitHubClient = (*MockGitHubClient)(nil)

func (m *MockGitHubClient) Configured() bool {
	return m.IsConfigured
}

func (m *MockGitHubClient) AuthCodeURL(state string) string {
	if m.AuthURL != "" {
		return m.AuthURL + "?state=" + state
	}
	return "https://github.com/login/oauth/authorize?state=" + state
}

func (m *MockGitHubClient) ExchangeProfile(ctx context.Context, code string) (*GitHubProfile, error) {
	if m.ExchangeProfileFunc != nil {
		return m.ExchangeProfileFunc(ctx, code)
	}
	return &GitHubProfile{
		ID:    "12345",
		Login: "octocat",
		Email: "octocat@example.com",
	}, nil
}
