package credential

import (
	"context"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/db/gen"
)

// MockResolver is a deterministic test double implementing Resolver.
type MockResolver struct {
	SaveOrgSecretFunc       func(ctx context.Context, req SaveSecretRequest) (gen.Credential, error)
	SaveOrgGitHubAppFunc    func(ctx context.Context, req SaveGitHubAppRequest) (gen.Credential, error)
	SaveOrgGitHubPATFunc    func(ctx context.Context, name, token string) (gen.Credential, error)
	ResolveOrgSecretFunc    func(ctx context.Context, provider string) (string, error)
	ResolveOrgGitHubFunc    func(ctx context.Context) (*GitHubCredential, error)
	ListOrgCredentialsFunc  func(ctx context.Context) ([]CredentialSummary, error)
	DeleteOrgCredentialFunc func(ctx context.Context, id uuid.UUID) error
}

var _ Resolver = (*MockResolver)(nil)

func (m *MockResolver) SaveOrgSecret(ctx context.Context, req SaveSecretRequest) (gen.Credential, error) {
	if m.SaveOrgSecretFunc != nil {
		return m.SaveOrgSecretFunc(ctx, req)
	}
	return gen.Credential{}, nil
}

func (m *MockResolver) SaveOrgGitHubApp(ctx context.Context, req SaveGitHubAppRequest) (gen.Credential, error) {
	if m.SaveOrgGitHubAppFunc != nil {
		return m.SaveOrgGitHubAppFunc(ctx, req)
	}
	return gen.Credential{}, nil
}

func (m *MockResolver) SaveOrgGitHubPAT(ctx context.Context, name, token string) (gen.Credential, error) {
	if m.SaveOrgGitHubPATFunc != nil {
		return m.SaveOrgGitHubPATFunc(ctx, name, token)
	}
	return gen.Credential{}, nil
}

func (m *MockResolver) ResolveOrgSecret(ctx context.Context, provider string) (string, error) {
	if m.ResolveOrgSecretFunc != nil {
		return m.ResolveOrgSecretFunc(ctx, provider)
	}
	return "", ErrCredentialNotFound
}

func (m *MockResolver) ResolveOrgGitHub(ctx context.Context) (*GitHubCredential, error) {
	if m.ResolveOrgGitHubFunc != nil {
		return m.ResolveOrgGitHubFunc(ctx)
	}
	return nil, ErrCredentialNotFound
}

func (m *MockResolver) ListOrgCredentials(ctx context.Context) ([]CredentialSummary, error) {
	if m.ListOrgCredentialsFunc != nil {
		return m.ListOrgCredentialsFunc(ctx)
	}
	return nil, nil
}

func (m *MockResolver) DeleteOrgCredential(ctx context.Context, id uuid.UUID) error {
	if m.DeleteOrgCredentialFunc != nil {
		return m.DeleteOrgCredentialFunc(ctx, id)
	}
	return nil
}
