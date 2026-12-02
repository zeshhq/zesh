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
