package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/handler"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/sse"
	"github.com/zeshhq/zesh/internal/workflow"
)

type mockPinger struct {
	pingFunc func(ctx context.Context) error
}

func (m *mockPinger) Ping(ctx context.Context) error {
	if m.pingFunc != nil {
		return m.pingFunc(ctx)
	}
	return nil
}

type noopTransactor struct {
	queries gen.Querier
}

func (n *noopTransactor) WithPgxTx(_ context.Context, fn func(tx pgx.Tx, q gen.Querier) error) error {
	return fn(nil, n.queries)
}

func newTestServer(pinger Pinger) *Server {
	if pinger == nil {
		pinger = &mockPinger{}
	}
	cfg := config.DefaultConfig()
	queries := &db.MockQuerier{}
	sm := auth.NewSessionManager(cfg.Security, cfg.Auth)
	mw := auth.NewMiddleware(sm, queries)
	authH := auth.NewHandler(cfg.Auth, cfg.App.Env, sm, queries, &auth.MockGitHubClient{})
	broker := sse.NewBroker()
	tx := &noopTransactor{queries: queries}
	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: os.TempDir()})
	if err != nil {
		panic(err)
	}

	return New(
		config.ServerConfig{
			Port:            8080,
			ReadTimeout:     5 * time.Second,
			WriteTimeout:    10 * time.Second,
			IdleTimeout:     15 * time.Second,
			ShutdownTimeout: 5 * time.Second,
			AllowedOrigins:  []string{"http://localhost:5173"},
		},
		pinger,
		mw,
		authH,
		handler.NewTaskHandler(queries, tx, &queue.MockEnqueuer{}),
		handler.NewExecutionHandler(queries, tx, &queue.MockEnqueuer{}, broker, workflow.NewCancelRegistry(), artStore),
		handler.NewCredentialHandler(&credential.MockResolver{}),
		handler.NewOrganizationHandler(queries, cfg),
		handler.NewWebhookHandler(cfg.Webhook, queries, tx, &queue.MockEnqueuer{}),
		handler.NewVCSHandler(&vcs.MockDiscoveryProvider{}, &credential.MockResolver{}, false),
	)
}

func TestNew_PanicsOnNilDB(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected New to panic when db is nil, but it did not")
		}
	}()

	_ = New(config.ServerConfig{}, nil, nil, nil, nil, nil, nil, nil, nil, nil)
}

func TestHealthEndpoint(t *testing.T) {
	s := newTestServer(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	s.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", rr.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response JSON: %v", err)
	}

	if body["status"] != "healthy" {
		t.Errorf("expected status 'healthy', got %v", body["status"])
	}
	if body["timestamp"] == nil {
		t.Errorf("expected timestamp to be present in health response")
	}
}

func TestReadyEndpoint_HealthyDB(t *testing.T) {
	mock := &mockPinger{
		pingFunc: func(ctx context.Context) error {
			return nil
		},
	}
	s := newTestServer(mock)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rr := httptest.NewRecorder()

	s.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", rr.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response JSON: %v", err)
	}

	if body["status"] != "ready" {
		t.Errorf("expected status 'ready', got %v", body["status"])
	}
}

func TestReadyEndpoint_UnhealthyDB(t *testing.T) {
	mock := &mockPinger{
		pingFunc: func(ctx context.Context) error {
			return errors.New("database connection refused")
		},
	}
	s := newTestServer(mock)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rr := httptest.NewRecorder()

	s.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503 Service Unavailable, got %d", rr.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response JSON: %v", err)
	}

	if body["status"] != "unavailable" {
		t.Errorf("expected status 'unavailable', got %v", body["status"])
	}
	if body["error"] == nil {
		t.Errorf("expected error field in response")
	}
}

func TestCORS_PreflightAndAllowedOrigin(t *testing.T) {
	s := newTestServer(nil)

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/tasks", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rr := httptest.NewRecorder()

	s.Handler().ServeHTTP(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content for OPTIONS, got %d", rr.Code)
	}
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("expected Access-Control-Allow-Origin http://localhost:5173, got %q", got)
	}
	if got := rr.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("expected Access-Control-Allow-Credentials true, got %q", got)
	}

	disallowed := httptest.NewRequest(http.MethodGet, "/health", nil)
	disallowed.Header.Set("Origin", "https://evil.example.com")
	rr2 := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr2, disallowed)
	if got := rr2.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty CORS header for disallowed origin, got %q", got)
	}
}

func TestRecoverer_HandlesHandlerPanic(t *testing.T) {
	h := Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("unexpected boom")
	}))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error, got %d", rr.Code)
	}
}

func TestEndToEnd_AuthAndTaskCreationFlow(t *testing.T) {
	cfg := config.DefaultConfig()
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
		CreateTaskFunc: func(_ context.Context, arg gen.CreateTaskParams) (gen.Task, error) {
			return gen.Task{
				ID:           uuid.New(),
				UserID:       arg.UserID,
				Title:        arg.Title,
				Prompt:       arg.Prompt,
				RepoFullName: arg.RepoFullName,
				Status:       arg.Status,
			}, nil
		},
		CreateExecutionFunc: func(_ context.Context, arg gen.CreateExecutionParams) (gen.Execution, error) {
			return gen.Execution{
				ID:         uuid.New(),
				TaskID:     arg.TaskID,
				WorkflowID: arg.WorkflowID,
				Status:     arg.Status,
			}, nil
		},
	}

	sm := auth.NewSessionManager(cfg.Security, cfg.Auth)
	mw := auth.NewMiddleware(sm, queries)
	authH := auth.NewHandler(cfg.Auth, cfg.App.Env, sm, queries, &auth.MockGitHubClient{})
	tx := &noopTransactor{queries: queries}
	broker := sse.NewBroker()
	defer broker.Close()
	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}

	srv := New(
		cfg.Server,
		&mockPinger{},
		mw,
		authH,
		handler.NewTaskHandler(queries, tx, &queue.MockEnqueuer{}),
		handler.NewExecutionHandler(queries, tx, &queue.MockEnqueuer{}, broker, workflow.NewCancelRegistry(), artStore),
		handler.NewCredentialHandler(&credential.MockResolver{}),
		handler.NewOrganizationHandler(queries, cfg),
		handler.NewWebhookHandler(cfg.Webhook, queries, tx, &queue.MockEnqueuer{}),
		handler.NewVCSHandler(&vcs.MockDiscoveryProvider{}, &credential.MockResolver{}, false),
	)

	// Unauthenticated POST /api/v1/tasks returns 401.
	unauthRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unauthRR, httptest.NewRequest(http.MethodPost, "/api/v1/tasks", nil))
	if unauthRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", unauthRR.Code)
	}

	// Dev login issues session cookie.
	loginRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRR, httptest.NewRequest(http.MethodPost, "/api/v1/auth/dev/login", nil))
	if loginRR.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on dev login, got %d", loginRR.Code)
	}
	cookie := loginRR.Result().Cookies()[0]

	// Authenticated POST /api/v1/tasks returns 201 Created.
	taskBody, _ := json.Marshal(map[string]string{
		"title":          "Fix bug",
		"prompt":         "Resolve race condition",
		"repo_full_name": "zeshhq/zesh",
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(taskBody))
	createReq.AddCookie(cookie)
	createRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(createRR, createReq)

	if createRR.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", createRR.Code, createRR.Body.String())
	}

	// Auth providers endpoint returns capabilities without requiring a session cookie.
	provRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(provRR, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", nil))
	if provRR.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on /api/v1/auth/providers, got %d", provRR.Code)
	}

	// Embedded SPA root serves index.html once web-build has run.
	spaRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(spaRR, httptest.NewRequest(http.MethodGet, "/", nil))
	if spaRR.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on /, got %d: %s", spaRR.Code, spaRR.Body.String())
	}
}
