package credential

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/security"
)

func newTestCipher(t *testing.T) *security.Cipher {
	t.Helper()
	c, err := security.NewCipher(config.SecurityConfig{
		EncryptionKey: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}
	return c
}

func newInMemoryQuerier() (*db.MockQuerier, map[uuid.UUID]gen.Credential) {
	var mu sync.Mutex
	records := make(map[uuid.UUID]gen.Credential)
	now := time.Now().UTC()

	mq := &db.MockQuerier{
		CreateCredentialFunc: func(_ context.Context, arg gen.CreateCredentialParams) (gen.Credential, error) {
			mu.Lock()
			defer mu.Unlock()
			now = now.Add(time.Second)
			rec := gen.Credential{
				ID:              uuid.New(),
				UserID:          arg.UserID,
				Name:            arg.Name,
				Provider:        arg.Provider,
				KeyID:           arg.KeyID,
				EncryptedSecret: arg.EncryptedSecret,
				Metadata:        arg.Metadata,
				CreatedAt:       pgtype.Timestamptz{Time: now, Valid: true},
				UpdatedAt:       pgtype.Timestamptz{Time: now, Valid: true},
			}
			records[rec.ID] = rec
			return rec, nil
		},
		GetCredentialByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Credential, error) {
			mu.Lock()
			defer mu.Unlock()
			rec, ok := records[id]
			if !ok {
				return gen.Credential{}, pgx.ErrNoRows
			}
			return rec, nil
		},
		GetSystemCredentialByProviderFunc: func(_ context.Context, provider string) (gen.Credential, error) {
			mu.Lock()
			defer mu.Unlock()
			var latest gen.Credential
			found := false
			for _, rec := range records {
				if rec.UserID == nil && rec.Provider == provider {
					if !found || rec.UpdatedAt.Time.After(latest.UpdatedAt.Time) {
						latest = rec
						found = true
					}
				}
			}
			if !found {
				return gen.Credential{}, pgx.ErrNoRows
			}
			return latest, nil
		},
		ListSystemCredentialsFunc: func(_ context.Context) ([]gen.Credential, error) {
			mu.Lock()
			defer mu.Unlock()
			var out []gen.Credential
			for _, rec := range records {
				if rec.UserID == nil {
					out = append(out, rec)
				}
			}
			return out, nil
		},
		DeleteCredentialFunc: func(_ context.Context, id uuid.UUID) error {
			mu.Lock()
			defer mu.Unlock()
			delete(records, id)
			return nil
		},
	}

	return mq, records
}

func TestStore_SaveAndResolveOrgSecret(t *testing.T) {
	ctx := context.Background()
	mq, records := newInMemoryQuerier()
	store := NewStore(mq, newTestCipher(t))

	saved, err := store.SaveOrgSecret(ctx, SaveSecretRequest{
		Provider: ProviderGemini,
		Secret:   []byte("AIzaSyTestSecret"),
	})
	if err != nil {
		t.Fatalf("SaveOrgSecret failed: %v", err)
	}
	if saved.UserID != nil {
		t.Fatalf("expected nil UserID for org credential")
	}
	if saved.Name != DefaultCredentialName {
		t.Fatalf("expected default name %q, got %q", DefaultCredentialName, saved.Name)
	}
	if bytes.Contains(records[saved.ID].EncryptedSecret, []byte("AIzaSyTestSecret")) {
		t.Fatalf("secret must not be stored in plaintext")
	}

	resolved, err := store.ResolveOrgSecret(ctx, ProviderGemini)
	if err != nil {
		t.Fatalf("ResolveOrgSecret failed: %v", err)
	}
	if resolved != "AIzaSyTestSecret" {
		t.Fatalf("got %q, want %q", resolved, "AIzaSyTestSecret")
	}

	// Re-saving with same provider & name replaces previous credential cleanly.
	replaced, err := store.SaveOrgSecret(ctx, SaveSecretRequest{
		Provider: ProviderGemini,
		Secret:   []byte("AIzaSyRotatedSecret"),
	})
	if err != nil {
		t.Fatalf("re-save failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record after replacement, got %d", len(records))
	}
	if replaced.ID == saved.ID {
		t.Fatalf("expected new ID after replacement")
	}

	resolved, err = store.ResolveOrgSecret(ctx, ProviderGemini)
	if err != nil {
		t.Fatalf("ResolveOrgSecret after replace failed: %v", err)
	}
	if resolved != "AIzaSyRotatedSecret" {
		t.Fatalf("got %q, want %q", resolved, "AIzaSyRotatedSecret")
	}
}

func TestStore_SaveAndResolveOrgGitHub_BothMethods(t *testing.T) {
	ctx := context.Background()
	mq, _ := newInMemoryQuerier()
	store := NewStore(mq, newTestCipher(t))

	if _, err := store.ResolveOrgGitHub(ctx); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("expected ErrCredentialNotFound when unconfigured, got %v", err)
	}

	// Onboard first with org PAT.
	if _, err := store.SaveOrgGitHubPAT(ctx, "", "ghp_org_token_123"); err != nil {
		t.Fatalf("SaveOrgGitHubPAT failed: %v", err)
	}

	ghCred, err := store.ResolveOrgGitHub(ctx)
	if err != nil {
		t.Fatalf("ResolveOrgGitHub (PAT) failed: %v", err)
	}
	if ghCred.Method != GitHubAuthPAT || ghCred.Token != "ghp_org_token_123" {
		t.Fatalf("unexpected PAT credential: %+v", ghCred)
	}

	// Later configure GitHub App -> newest org GitHub credential takes precedence.
	pemKey := []byte("-----BEGIN RSA PRIVATE KEY-----\ntest\n-----END RSA PRIVATE KEY-----")
	if _, err := store.SaveOrgGitHubApp(ctx, SaveGitHubAppRequest{
		AppID:          12345,
		InstallationID: 67890,
		PrivateKeyPEM:  pemKey,
	}); err != nil {
		t.Fatalf("SaveOrgGitHubApp failed: %v", err)
	}

	ghCred, err = store.ResolveOrgGitHub(ctx)
	if err != nil {
		t.Fatalf("ResolveOrgGitHub (App) failed: %v", err)
	}
	if ghCred.Method != GitHubAuthApp {
		t.Fatalf("expected GitHubAuthApp, got %q", ghCred.Method)
	}
	if ghCred.AppID != 12345 || ghCred.InstallationID != 67890 {
		t.Fatalf("unexpected App metadata: %+v", ghCred)
	}
	if !bytes.Equal(ghCred.PrivateKeyPEM, pemKey) {
		t.Fatalf("private key PEM mismatch")
	}
}

func TestStore_ListAndDeleteOrgCredentials(t *testing.T) {
	ctx := context.Background()
	mq, records := newInMemoryQuerier()
	store := NewStore(mq, newTestCipher(t))

	saved, err := store.SaveOrgGitHubPAT(ctx, "onboarding-pat", "ghp_secret")
	if err != nil {
		t.Fatalf("SaveOrgGitHubPAT failed: %v", err)
	}

	// Add a user-scoped credential directly to ensure DeleteOrgCredential rejects non-org records.
	userID := uuid.New()
	userCredID := uuid.New()
	records[userCredID] = gen.Credential{
		ID:       userCredID,
		UserID:   &userID,
		Name:     "personal",
		Provider: ProviderGitHubPAT,
	}

	summaries, err := store.ListOrgCredentials(ctx)
	if err != nil {
		t.Fatalf("ListOrgCredentials failed: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != saved.ID {
		t.Fatalf("unexpected summaries: %+v", summaries)
	}

	if err := store.DeleteOrgCredential(ctx, userCredID); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("expected ErrCredentialNotFound when deleting user-scoped cred, got %v", err)
	}

	if err := store.DeleteOrgCredential(ctx, saved.ID); err != nil {
		t.Fatalf("DeleteOrgCredential failed: %v", err)
	}
	if _, err := store.ResolveOrgGitHub(ctx); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("expected ErrCredentialNotFound after delete, got %v", err)
	}
}

func TestStore_ValidationErrors(t *testing.T) {
	ctx := context.Background()
	mq, _ := newInMemoryQuerier()
	store := NewStore(mq, newTestCipher(t))

	if _, err := store.SaveOrgSecret(ctx, SaveSecretRequest{Provider: "", Secret: []byte("x")}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty provider, got %v", err)
	}
	if _, err := store.SaveOrgSecret(ctx, SaveSecretRequest{Provider: ProviderGemini, Secret: nil}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty secret, got %v", err)
	}
	if _, err := store.SaveOrgGitHubPAT(ctx, "", "   "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank PAT, got %v", err)
	}
	if _, err := store.SaveOrgGitHubApp(ctx, SaveGitHubAppRequest{AppID: 0, InstallationID: 1, PrivateKeyPEM: []byte("k")}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid AppID, got %v", err)
	}
}
