package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
)

func TestGitHubOAuthFlow_FirstUserBecomesOwner(t *testing.T) {
	sm := newTestSessionManager()
	var savedUser gen.User

	queries := &db.MockQuerier{
		GetUserByGithubIDFunc: func(context.Context, string) (gen.User, error) {
			return gen.User{}, pgx.ErrNoRows
		},
		CountUsersFunc: func(context.Context) (int64, error) {
			return 0, nil
		},
		CreateUserFunc: func(_ context.Context, arg gen.CreateUserParams) (gen.User, error) {
			savedUser = gen.User{
				ID:          uuid.New(),
				GithubID:    arg.GithubID,
				GithubLogin: arg.GithubLogin,
				Email:       arg.Email,
				Role:        arg.Role,
				CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			return savedUser, nil
		},
	}

	gh := &MockGitHubClient{
		IsConfigured: true,
		ExchangeProfileFunc: func(_ context.Context, code string) (*GitHubProfile, error) {
			if code != "auth-code-123" {
				t.Fatalf("unexpected code %q", code)
			}
			return &GitHubProfile{
				ID:    "4242",
				Login: "alice",
				Email: "alice@example.com",
			}, nil
		},
	}

	h := NewHandler(config.AuthConfig{}, config.EnvDevelopment, sm, queries, gh)

	loginReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/github/login", nil)
	loginRR := httptest.NewRecorder()
	h.HandleGitHubLogin(loginRR, loginReq)

	if loginRR.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", loginRR.Code)
	}
	location := loginRR.Header().Get("Location")
	if location == "" {
		t.Fatal("expected Location header on login redirect")
	}

	var stateCookie *http.Cookie
	for _, c := range loginRR.Result().Cookies() {
		if c.Name == OAuthStateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("expected oauth state cookie")
	}

	// Extract state query parameter from Location URL.
	parsedLoc, err := http.NewRequest(http.MethodGet, location, nil)
	if err != nil {
		t.Fatalf("parse location URL: %v", err)
	}
	state := parsedLoc.URL.Query().Get("state")

	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/github/callback?format=json&code=auth-code-123&state="+state, nil)
	cbReq.AddCookie(stateCookie)
	cbRR := httptest.NewRecorder()
	h.HandleGitHubCallback(cbRR, cbReq)

	if cbRR.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on callback, got %d: %s", cbRR.Code, cbRR.Body.String())
	}
	if savedUser.Role != RoleOwner {
		t.Fatalf("expected first user role %q, got %q", RoleOwner, savedUser.Role)
	}

	var sessionCookie *http.Cookie
	for _, c := range cbRR.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("expected session cookie after callback")
	}
}

func TestDevLogin_DisabledInProduction(t *testing.T) {
	sm := newTestSessionManager()
	queries := &db.MockQuerier{}
	h := NewHandler(config.AuthConfig{DevAuthEnabled: true}, config.EnvProduction, sm, queries, &MockGitHubClient{})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/dev/login", nil)
	rr := httptest.NewRecorder()
	h.HandleDevLogin(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden in production, got %d", rr.Code)
	}
}

func TestDevLogin_AndMiddlewareRBAC(t *testing.T) {
	sm := newTestSessionManager()
	users := make(map[uuid.UUID]gen.User)

	queries := &db.MockQuerier{
		GetUserByGithubIDFunc: func(context.Context, string) (gen.User, error) {
			return gen.User{}, pgx.ErrNoRows
		},
		CountUsersFunc: func(context.Context) (int64, error) {
			return int64(len(users)), nil
		},
		CreateUserFunc: func(_ context.Context, arg gen.CreateUserParams) (gen.User, error) {
			u := gen.User{
				ID:          uuid.New(),
				GithubID:    arg.GithubID,
				GithubLogin: arg.GithubLogin,
				Email:       arg.Email,
				Role:        arg.Role,
				CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			users[u.ID] = u
			return u, nil
		},
		GetUserByIDFunc: func(_ context.Context, id uuid.UUID) (gen.User, error) {
			u, ok := users[id]
			if !ok {
				return gen.User{}, pgx.ErrNoRows
			}
			return u, nil
		},
	}

	h := NewHandler(config.AuthConfig{DevAuthEnabled: true}, config.EnvDevelopment, sm, queries, &MockGitHubClient{})
	mw := NewMiddleware(sm, queries)

	body, _ := json.Marshal(map[string]string{
		"github_login": "viewer-user",
		"role":         RoleViewer,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/dev/login", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	h.HandleDevLogin(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from dev login, got %d: %s", rr.Code, rr.Body.String())
	}

	sessionCookie := rr.Result().Cookies()[0]

	protectedViewer := mw.RequireAuth(mw.RequireRole(RoleViewer)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok || u.Role != RoleViewer {
			t.Fatalf("expected viewer user in context, got %+v (ok=%v)", u, ok)
		}
		w.WriteHeader(http.StatusOK)
	})))

	protectedAdmin := mw.RequireAuth(mw.RequireRole(RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// Unauthenticated request fails with 401.
	unauthRR := httptest.NewRecorder()
	protectedViewer.ServeHTTP(unauthRR, httptest.NewRequest(http.MethodGet, "/test", nil))
	if unauthRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated request, got %d", unauthRR.Code)
	}

	// Viewer passes viewer check.
	viewerReq := httptest.NewRequest(http.MethodGet, "/test", nil)
	viewerReq.AddCookie(sessionCookie)
	viewerRR := httptest.NewRecorder()
	protectedViewer.ServeHTTP(viewerRR, viewerReq)
	if viewerRR.Code != http.StatusOK {
		t.Fatalf("expected 200 for viewer on viewer route, got %d", viewerRR.Code)
	}

	// Viewer fails admin check with 403.
	adminReq := httptest.NewRequest(http.MethodPost, "/test", nil)
	adminReq.AddCookie(sessionCookie)
	adminRR := httptest.NewRecorder()
	protectedAdmin.ServeHTTP(adminRR, adminReq)
	if adminRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on admin route, got %d", adminRR.Code)
	}
}

func TestHandleProviders_RespectsEnvAndGitHubConfig(t *testing.T) {
	sm := newTestSessionManager()
	queries := &db.MockQuerier{}

	devH := NewHandler(
		config.AuthConfig{DevAuthEnabled: true},
		config.EnvDevelopment,
		sm,
		queries,
		&MockGitHubClient{IsConfigured: false},
	)
	devRR := httptest.NewRecorder()
	devH.HandleProviders(devRR, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", nil))
	if devRR.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", devRR.Code)
	}
	var devBody map[string]bool
	if err := json.Unmarshal(devRR.Body.Bytes(), &devBody); err != nil {
		t.Fatalf("decode dev providers: %v", err)
	}
	if !devBody["dev_auth_enabled"] || devBody["github_oauth_configured"] {
		t.Fatalf("unexpected dev providers payload: %+v", devBody)
	}

	prodH := NewHandler(
		config.AuthConfig{DevAuthEnabled: true},
		config.EnvProduction,
		sm,
		queries,
		&MockGitHubClient{IsConfigured: true},
	)
	prodRR := httptest.NewRecorder()
	prodH.HandleProviders(prodRR, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", nil))
	var prodBody map[string]bool
	if err := json.Unmarshal(prodRR.Body.Bytes(), &prodBody); err != nil {
		t.Fatalf("decode prod providers: %v", err)
	}
	if prodBody["dev_auth_enabled"] || !prodBody["github_oauth_configured"] {
		t.Fatalf("unexpected prod providers payload: %+v", prodBody)
	}
}
