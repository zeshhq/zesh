package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/credential"
)

// CredentialHandler manages encrypted organization-level credentials.
// Secrets are write-only; list responses expose non-secret metadata only.
type CredentialHandler struct {
	creds credential.Resolver
}

// NewCredentialHandler constructs a CredentialHandler with its required resolver.
func NewCredentialHandler(creds credential.Resolver) *CredentialHandler {
	if creds == nil {
		panic("handler: credential resolver cannot be nil")
	}
	return &CredentialHandler{creds: creds}
}

type createCredentialRequest struct {
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	KeyID          string `json:"key_id"`
	Secret         string `json:"secret"`
	AppID          int64  `json:"app_id"`
	InstallationID int64  `json:"installation_id"`
	PrivateKeyPEM  string `json:"private_key_pem"`
}

// List returns non-secret summaries for all configured organization credentials.
func (h *CredentialHandler) List(w http.ResponseWriter, r *http.Request) {
	summaries, err := h.creds.ListOrgCredentials(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_credentials_failed", "failed to list credentials")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"credentials": summaries,
	})
}

// Create encrypts and stores an organization-level LLM API key, GitHub PAT, or GitHub App.
func (h *CredentialHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createCredentialRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	provider := strings.TrimSpace(req.Provider)
	name := strings.TrimSpace(req.Name)

	var (
		saved gen.Credential
		err   error
	)

	switch provider {
	case credential.ProviderGemini, "openai", "anthropic":
		if strings.TrimSpace(req.Secret) == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "secret is required")
			return
		}
		saved, err = h.creds.SaveOrgSecret(r.Context(), credential.SaveSecretRequest{
			Name:     name,
			Provider: provider,
			KeyID:    strings.TrimSpace(req.KeyID),
			Secret:   []byte(req.Secret),
		})
	case credential.ProviderGitHubPAT:
		saved, err = h.creds.SaveOrgGitHubPAT(r.Context(), name, req.Secret)
	case credential.ProviderGitHubApp:
		saved, err = h.creds.SaveOrgGitHubApp(r.Context(), credential.SaveGitHubAppRequest{
			Name:           name,
			AppID:          req.AppID,
			InstallationID: req.InstallationID,
			PrivateKeyPEM:  []byte(req.PrivateKeyPEM),
		})
	default:
		writeError(w, http.StatusBadRequest, "validation_error", "unsupported credential provider")
		return
	}

	if err != nil {
		if errors.Is(err, credential.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "validation_error", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "save_credential_failed", "failed to save credential")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"credential": credential.CredentialSummary{
			ID:        saved.ID,
			Name:      saved.Name,
			Provider:  saved.Provider,
			KeyID:     saved.KeyID.String,
			Metadata:  saved.Metadata,
			CreatedAt: saved.CreatedAt.Time,
			UpdatedAt: saved.UpdatedAt.Time,
		},
	})
}

// Delete removes an organization-level credential by ID.
func (h *CredentialHandler) Delete(w http.ResponseWriter, r *http.Request) {
	credID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid credential id")
		return
	}

	if err := h.creds.DeleteOrgCredential(r.Context(), credID); err != nil {
		if errors.Is(err, credential.ErrCredentialNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "credential not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "delete_credential_failed", "failed to delete credential")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
