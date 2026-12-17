package vcs

import "context"

// MockProvider is a deterministic test double implementing Provider.
type MockProvider struct {
	IDFunc                func() string
	GetCloneAuthFunc      func(ctx context.Context, repoFullName string) (CloneAuth, error)
	CreatePullRequestFunc func(ctx context.Context, req PRRequest) (*PRDetails, error)
	GetFileContentsFunc   func(ctx context.Context, repoFullName, ref, path string) ([]byte, error)
}

var _ Provider = (*MockProvider)(nil)

func (m *MockProvider) ID() string {
	if m.IDFunc != nil {
		return m.IDFunc()
	}
	return "mock-vcs"
}

func (m *MockProvider) GetCloneAuth(ctx context.Context, repoFullName string) (CloneAuth, error) {
	if m.GetCloneAuthFunc != nil {
		return m.GetCloneAuthFunc(ctx, repoFullName)
	}
	return CloneAuth{}, nil
}

func (m *MockProvider) CreatePullRequest(ctx context.Context, req PRRequest) (*PRDetails, error) {
	if m.CreatePullRequestFunc != nil {
		return m.CreatePullRequestFunc(ctx, req)
	}
	return &PRDetails{}, nil
}

func (m *MockProvider) GetFileContents(ctx context.Context, repoFullName, ref, path string) ([]byte, error) {
	if m.GetFileContentsFunc != nil {
		return m.GetFileContentsFunc(ctx, repoFullName, ref, path)
	}
	return nil, nil
}

// MockDiscoveryProvider is a deterministic test double implementing DiscoveryProvider.
type MockDiscoveryProvider struct {
	CheckConnectionFunc     func(ctx context.Context) (*ConnectionStatus, error)
	ListRepositoriesFunc    func(ctx context.Context, query string) ([]Repository, error)
	ListBranchesFunc        func(ctx context.Context, repoFullName string) ([]Branch, error)
	ListIssuesFunc          func(ctx context.Context, repoFullName, query string) ([]Issue, error)
	CompleteAppManifestFunc func(ctx context.Context, code string) (*ManifestAppCredentials, error)
}

var _ DiscoveryProvider = (*MockDiscoveryProvider)(nil)

func (m *MockDiscoveryProvider) CheckConnection(ctx context.Context) (*ConnectionStatus, error) {
	if m.CheckConnectionFunc != nil {
		return m.CheckConnectionFunc(ctx)
	}
	return &ConnectionStatus{Connected: false}, nil
}

func (m *MockDiscoveryProvider) ListRepositories(ctx context.Context, query string) ([]Repository, error) {
	if m.ListRepositoriesFunc != nil {
		return m.ListRepositoriesFunc(ctx, query)
	}
	return []Repository{}, nil
}

func (m *MockDiscoveryProvider) ListBranches(ctx context.Context, repoFullName string) ([]Branch, error) {
	if m.ListBranchesFunc != nil {
		return m.ListBranchesFunc(ctx, repoFullName)
	}
	return []Branch{}, nil
}

func (m *MockDiscoveryProvider) ListIssues(ctx context.Context, repoFullName, query string) ([]Issue, error) {
	if m.ListIssuesFunc != nil {
		return m.ListIssuesFunc(ctx, repoFullName, query)
	}
	return []Issue{}, nil
}

func (m *MockDiscoveryProvider) CompleteAppManifest(ctx context.Context, code string) (*ManifestAppCredentials, error) {
	if m.CompleteAppManifestFunc != nil {
		return m.CompleteAppManifestFunc(ctx, code)
	}
	return &ManifestAppCredentials{}, nil
}
