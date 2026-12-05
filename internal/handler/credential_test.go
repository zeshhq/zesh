package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/credential"
)

func TestCredentialHandler_CRUD(t *testing.T) {
	credID := uuid.New()
	mockCreds := &credential.MockResolver{
		ListOrgCredentialsFunc: func(context.Context) ([]credential.CredentialSummary, error) {
			return []credential.CredentialSummary{
				{ID: credID, Name: "default", Provider: credential.ProviderGemini, CreatedAt: time.Now()},
			}, nil
		},
		SaveOrgSecretFunc: func(_ context.Context, req credential.SaveSecretRequest) (gen.Credential, error) {
			return gen.Credential{
				ID:        credID,
				Name:      "default",
				Provider:  req.Provider,
				CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}, nil
		},
		DeleteOrgCredentialFunc: func(_ context.Context, id uuid.UUID) error {
			if id != credID {
				return credential.ErrCredentialNotFound
			}
			return nil
		},
	}

	h := NewCredentialHandler(mockCreds)

	// List
	listRR := httptest.NewRecorder()
	h.List(listRR, httptest.NewRequest(http.MethodGet, "/api/v1/credentials", nil))
	if listRR.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", listRR.Code)
	}
	if bytes.Contains(listRR.Body.Bytes(), []byte("super-secret")) {
		t.Fatal("list response must never expose secret material")
	}

	// Create Gemini secret
	createBody, _ := json.Marshal(map[string]string{
		"provider": credential.ProviderGemini,
		"name":     "default",
		"secret":   "AIza-test-secret",
	})
	createRR := httptest.NewRecorder()
	h.Create(createRR, httptest.NewRequest(http.MethodPost, "/api/v1/credentials", bytes.NewReader(createBody)))
	if createRR.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", createRR.Code, createRR.Body.String())
	}
	if bytes.Contains(createRR.Body.Bytes(), []byte("AIza-test-secret")) {
		t.Fatal("create response must never echo back secret")
	}

	// Delete missing returns 404
	delMissingReq := httptest.NewRequest(http.MethodDelete, "/api/v1/credentials/"+uuid.NewString(), nil)
	delMissingReq.SetPathValue("id", uuid.NewString())
	delMissingRR := httptest.NewRecorder()
	h.Delete(delMissingRR, delMissingReq)
	if delMissingRR.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", delMissingRR.Code)
	}

	// Delete existing returns 204
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/credentials/"+credID.String(), nil)
	delReq.SetPathValue("id", credID.String())
	delRR := httptest.NewRecorder()
	h.Delete(delRR, delReq)
	if delRR.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", delRR.Code)
	}
}
