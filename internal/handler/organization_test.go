package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
)

func TestOrganizationHandler_UpdateUserRole_ProtectsLastOwner(t *testing.T) {
	owner := testUser(auth.RoleOwner)
	member := testUser(auth.RoleMember)

	queries := &db.MockQuerier{
		GetUserByIDFunc: func(_ context.Context, id uuid.UUID) (gen.User, error) {
			switch id {
			case owner.ID:
				return owner, nil
			case member.ID:
				return member, nil
			default:
				return gen.User{}, nil
			}
		},
		ListUsersFunc: func(context.Context) ([]gen.User, error) {
			return []gen.User{owner, member}, nil
		},
		UpdateUserRoleFunc: func(_ context.Context, arg gen.UpdateUserRoleParams) (gen.User, error) {
			u := member
			u.Role = arg.Role
			return u, nil
		},
	}

	h := NewOrganizationHandler(queries, config.DefaultConfig())

	// Demoting sole owner must fail with 409 Conflict.
	body, _ := json.Marshal(map[string]string{"role": auth.RoleAdmin})
	reqSelf := httptest.NewRequest(http.MethodPatch, "/api/v1/users/"+owner.ID.String()+"/role", bytes.NewReader(body))
	reqSelf.SetPathValue("id", owner.ID.String())
	reqSelf = reqSelf.WithContext(auth.WithUser(reqSelf.Context(), owner))
	rrSelf := httptest.NewRecorder()
	h.UpdateUserRole(rrSelf, reqSelf)
	if rrSelf.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when demoting sole owner, got %d", rrSelf.Code)
	}

	// Promoting another member succeeds.
	reqOther := httptest.NewRequest(http.MethodPatch, "/api/v1/users/"+member.ID.String()+"/role", bytes.NewReader(body))
	reqOther.SetPathValue("id", member.ID.String())
	reqOther = reqOther.WithContext(auth.WithUser(reqOther.Context(), owner))
	rrOther := httptest.NewRecorder()
	h.UpdateUserRole(rrOther, reqOther)
	if rrOther.Code != http.StatusOK {
		t.Fatalf("expected 200 OK promoting member, got %d: %s", rrOther.Code, rrOther.Body.String())
	}
}

func TestOrganizationHandler_GetSettings_ExcludesSecrets(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Agent.APIKey = "super-secret-llm-key"
	cfg.Auth.GitHubClientSecret = "super-secret-oauth-secret"

	h := NewOrganizationHandler(&db.MockQuerier{}, cfg)
	rr := httptest.NewRecorder()
	h.GetSettings(rr, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rr.Code)
	}
	if bytes.Contains(rr.Body.Bytes(), []byte("super-secret")) {
		t.Fatal("settings response leaked secret material")
	}

	var resp struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode settings response: %v", err)
	}
	if resp.Settings["agent_api_key_configured"] != true {
		t.Fatalf("expected agent_api_key_configured=true, got %v", resp.Settings["agent_api_key_configured"])
	}
}
