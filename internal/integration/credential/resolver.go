package credential

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/security"
)

const (
	DefaultCredentialName = "default"

	ProviderGitHubApp = "github_app"
	ProviderGitHubPAT = "github_pat"
	ProviderGemini    = "gemini"
)

var (
	ErrCredentialNotFound = errors.New("credential: not found")
	ErrInvalidInput       = errors.New("credential: invalid input")
)

// GitHubAuthMethod identifies how the organization authenticates with GitHub.
type GitHubAuthMethod string

const (
	GitHubAuthApp GitHubAuthMethod = "app"
	GitHubAuthPAT GitHubAuthMethod = "pat"
)

// GitHubAppMetadata holds non-secret identifiers required for GitHub App JWT exchange.
type GitHubAppMetadata struct {
	AppID          int64 `json:"app_id"`
	InstallationID int64 `json:"installation_id"`
}

// GitHubCredential represents decrypted organization-level GitHub credentials in memory.
type GitHubCredential struct {
	Method         GitHubAuthMethod
	Token          string
	AppID          int64
	InstallationID int64
	PrivateKeyPEM  []byte
}

// SaveSecretRequest defines inputs for persisting an encrypted organization-level secret.
type SaveSecretRequest struct {
	Name     string
	Provider string
	KeyID    string
	Secret   []byte
	Metadata any
}

// SaveGitHubAppRequest defines inputs for persisting an organization GitHub App installation.
type SaveGitHubAppRequest struct {
	Name           string
	AppID          int64
	InstallationID int64
	PrivateKeyPEM  []byte
}

// CredentialSummary exposes non-secret metadata for listing configured credentials.
type CredentialSummary struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	Provider  string          `json:"provider"`
	KeyID     string          `json:"key_id,omitempty"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Resolver manages encrypted organization-level credentials (user_id IS NULL).
// User-level credential overrides will layer on top of this interface later.
type Resolver interface {
	SaveOrgSecret(ctx context.Context, req SaveSecretRequest) (gen.Credential, error)
	SaveOrgGitHubApp(ctx context.Context, req SaveGitHubAppRequest) (gen.Credential, error)
	SaveOrgGitHubPAT(ctx context.Context, name, token string) (gen.Credential, error)
	ResolveOrgSecret(ctx context.Context, provider string) (string, error)
	ResolveOrgGitHub(ctx context.Context) (*GitHubCredential, error)
	ListOrgCredentials(ctx context.Context) ([]CredentialSummary, error)
	DeleteOrgCredential(ctx context.Context, id uuid.UUID) error
}

// Store implements Resolver backed by PostgreSQL and AES-256-GCM encryption.
type Store struct {
	queries gen.Querier
	cipher  *security.Cipher
}

var _ Resolver = (*Store)(nil)

// NewStore constructs an organization credential Store with mandatory DB querier and cipher.
func NewStore(queries gen.Querier, cipher *security.Cipher) *Store {
	if queries == nil {
		panic("credential: querier cannot be nil")
	}
	if cipher == nil {
		panic("credential: cipher cannot be nil")
	}
	return &Store{
		queries: queries,
		cipher:  cipher,
	}
}

// SaveOrgSecret encrypts and persists an organization-level credential, replacing any
// existing organization credential with the same provider and name.
func (s *Store) SaveOrgSecret(ctx context.Context, req SaveSecretRequest) (gen.Credential, error) {
	provider := strings.TrimSpace(req.Provider)
	if provider == "" {
		return gen.Credential{}, fmt.Errorf("%w: provider cannot be empty", ErrInvalidInput)
	}
	if len(req.Secret) == 0 {
		return gen.Credential{}, fmt.Errorf("%w: secret cannot be empty", ErrInvalidInput)
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = DefaultCredentialName
	}

	var metaBytes []byte
	if req.Metadata != nil {
		encoded, err := json.Marshal(req.Metadata)
		if err != nil {
			return gen.Credential{}, fmt.Errorf("credential: marshal metadata: %w", err)
		}
		metaBytes = encoded
	}

	encrypted, err := s.cipher.Encrypt(req.Secret)
	if err != nil {
		return gen.Credential{}, fmt.Errorf("credential: encrypt secret: %w", err)
	}

	existing, err := s.queries.ListSystemCredentials(ctx)
	if err != nil {
		return gen.Credential{}, fmt.Errorf("credential: list existing org credentials: %w", err)
	}
	for _, cred := range existing {
		if cred.Provider == provider && cred.Name == name {
			if err := s.queries.DeleteCredential(ctx, cred.ID); err != nil {
				return gen.Credential{}, fmt.Errorf("credential: replace existing credential: %w", err)
			}
		}
	}

	keyID := pgtype.Text{String: req.KeyID, Valid: req.KeyID != ""}
	created, err := s.queries.CreateCredential(ctx, gen.CreateCredentialParams{
		UserID:          nil,
		Name:            name,
		Provider:        provider,
		KeyID:           keyID,
		EncryptedSecret: encrypted,
		Metadata:        metaBytes,
	})
	if err != nil {
		return gen.Credential{}, fmt.Errorf("credential: create org credential: %w", err)
	}

	return created, nil
}

// SaveOrgGitHubApp encrypts and stores an organization-level GitHub App private key and metadata.
func (s *Store) SaveOrgGitHubApp(ctx context.Context, req SaveGitHubAppRequest) (gen.Credential, error) {
	if req.AppID <= 0 {
		return gen.Credential{}, fmt.Errorf("%w: app_id must be positive", ErrInvalidInput)
	}
	if req.InstallationID <= 0 {
		return gen.Credential{}, fmt.Errorf("%w: installation_id must be positive", ErrInvalidInput)
	}
	if len(req.PrivateKeyPEM) == 0 {
		return gen.Credential{}, fmt.Errorf("%w: private key PEM cannot be empty", ErrInvalidInput)
	}

	return s.SaveOrgSecret(ctx, SaveSecretRequest{
		Name:     req.Name,
		Provider: ProviderGitHubApp,
		KeyID:    strconv.FormatInt(req.AppID, 10),
		Secret:   req.PrivateKeyPEM,
		Metadata: GitHubAppMetadata{
			AppID:          req.AppID,
			InstallationID: req.InstallationID,
		},
	})
}

// SaveOrgGitHubPAT encrypts and stores an organization-level GitHub Personal Access Token.
func (s *Store) SaveOrgGitHubPAT(ctx context.Context, name, token string) (gen.Credential, error) {
	if strings.TrimSpace(token) == "" {
		return gen.Credential{}, fmt.Errorf("%w: github PAT cannot be empty", ErrInvalidInput)
	}

	return s.SaveOrgSecret(ctx, SaveSecretRequest{
		Name:     name,
		Provider: ProviderGitHubPAT,
		Secret:   []byte(token),
	})
}

// ResolveOrgSecret fetches and decrypts the active organization secret for a provider.
func (s *Store) ResolveOrgSecret(ctx context.Context, provider string) (string, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return "", fmt.Errorf("%w: provider cannot be empty", ErrInvalidInput)
	}

	cred, err := s.queries.GetSystemCredentialByProvider(ctx, provider)
	if err != nil {
		if isNoRows(err) {
			return "", fmt.Errorf("%w: provider %s", ErrCredentialNotFound, provider)
		}
		return "", fmt.Errorf("credential: fetch org credential %s: %w", provider, err)
	}

	plaintext, err := s.cipher.Decrypt(cred.EncryptedSecret)
	if err != nil {
		return "", fmt.Errorf("credential: decrypt org credential %s: %w", provider, err)
	}

	return string(plaintext), nil
}

// ResolveOrgGitHub resolves the active organization GitHub credential, supporting both
// GitHub App installations and organization PATs. When both exist, the most recently
// updated credential is selected, preferring GitHub App on tie.
func (s *Store) ResolveOrgGitHub(ctx context.Context) (*GitHubCredential, error) {
	appCred, appFound, err := s.lookupSystemCredential(ctx, ProviderGitHubApp)
	if err != nil {
		return nil, err
	}

	patCred, patFound, err := s.lookupSystemCredential(ctx, ProviderGitHubPAT)
	if err != nil {
		return nil, err
	}

	if !appFound && !patFound {
		return nil, fmt.Errorf("%w: no organization github credential configured", ErrCredentialNotFound)
	}

	usePAT := patFound && (!appFound || patCred.UpdatedAt.Time.After(appCred.UpdatedAt.Time))
	if usePAT {
		plaintext, err := s.cipher.Decrypt(patCred.EncryptedSecret)
		if err != nil {
			return nil, fmt.Errorf("credential: decrypt org github PAT: %w", err)
		}
		return &GitHubCredential{
			Method: GitHubAuthPAT,
			Token:  string(plaintext),
		}, nil
	}

	var meta GitHubAppMetadata
	if err := json.Unmarshal(appCred.Metadata, &meta); err != nil {
		return nil, fmt.Errorf("credential: decode github app metadata: %w", err)
	}
	if meta.AppID <= 0 || meta.InstallationID <= 0 {
		return nil, fmt.Errorf("credential: invalid github app metadata")
	}

	pemBytes, err := s.cipher.Decrypt(appCred.EncryptedSecret)
	if err != nil {
		return nil, fmt.Errorf("credential: decrypt github app private key: %w", err)
	}

	return &GitHubCredential{
		Method:         GitHubAuthApp,
		AppID:          meta.AppID,
		InstallationID: meta.InstallationID,
		PrivateKeyPEM:  pemBytes,
	}, nil
}

// ListOrgCredentials returns non-secret summaries for all organization-level credentials.
func (s *Store) ListOrgCredentials(ctx context.Context) ([]CredentialSummary, error) {
	creds, err := s.queries.ListSystemCredentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("credential: list org credentials: %w", err)
	}

	summaries := make([]CredentialSummary, 0, len(creds))
	for _, c := range creds {
		summaries = append(summaries, CredentialSummary{
			ID:        c.ID,
			Name:      c.Name,
			Provider:  c.Provider,
			KeyID:     c.KeyID.String,
			Metadata:  c.Metadata,
			CreatedAt: c.CreatedAt.Time,
			UpdatedAt: c.UpdatedAt.Time,
		})
	}
	return summaries, nil
}

// DeleteOrgCredential removes an organization-level credential by ID.
func (s *Store) DeleteOrgCredential(ctx context.Context, id uuid.UUID) error {
	cred, err := s.queries.GetCredentialByID(ctx, id)
	if err != nil {
		if isNoRows(err) {
			return ErrCredentialNotFound
		}
		return fmt.Errorf("credential: lookup credential %s: %w", id, err)
	}
	if cred.UserID != nil {
		return ErrCredentialNotFound
	}

	if err := s.queries.DeleteCredential(ctx, id); err != nil {
		return fmt.Errorf("credential: delete credential %s: %w", id, err)
	}
	return nil
}

func (s *Store) lookupSystemCredential(ctx context.Context, provider string) (gen.Credential, bool, error) {
	cred, err := s.queries.GetSystemCredentialByProvider(ctx, provider)
	if err != nil {
		if isNoRows(err) {
			return gen.Credential{}, false, nil
		}
		return gen.Credential{}, false, fmt.Errorf("credential: fetch org credential %s: %w", provider, err)
	}
	return cred, true, nil
}

func isNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows)
}
