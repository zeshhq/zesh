package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river/rivertype"
	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/handler"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/sandbox"
	"github.com/zeshhq/zesh/internal/sse"
	"github.com/zeshhq/zesh/internal/workflow"
)

type smokeSandboxManager struct {
	createFn func(ctx context.Context, opts sandbox.CreateOpts) (sandbox.Sandbox, error)
}

func (m *smokeSandboxManager) Create(ctx context.Context, opts sandbox.CreateOpts) (sandbox.Sandbox, error) {
	return m.createFn(ctx, opts)
}

func (m *smokeSandboxManager) Close() error { return nil }

func TestE2E_WebhookToPlaywrightVerifiedPR(t *testing.T) {
	ctx := context.Background()
	cfg := config.DefaultConfig()
	cfg.Webhook.GitHubSecret = "e2e-webhook-secret"
	cfg.Workflow.PlaywrightEnabled = true
	cfg.Workflow.DraftPR = true

	var (
		mu         sync.Mutex
		users      = make(map[uuid.UUID]gen.User)
		usersByGH  = make(map[string]gen.User)
		tasks      = make(map[uuid.UUID]gen.Task)
		executions = make(map[uuid.UUID]gen.Execution)
		steps      = make(map[uuid.UUID]gen.ExecutionStep)
		stepOrder  []uuid.UUID
		artifacts  = make(map[uuid.UUID]gen.Artifact)
		enqueued   []queue.ExecuteTaskArgs
		capturedPR vcs.PRRequest
	)

	queries := &db.MockQuerier{
		CountUsersFunc: func(context.Context) (int64, error) {
			mu.Lock()
			defer mu.Unlock()
			return int64(len(users)), nil
		},
		CreateUserFunc: func(_ context.Context, arg gen.CreateUserParams) (gen.User, error) {
			mu.Lock()
			defer mu.Unlock()
			u := gen.User{
				ID:          uuid.New(),
				GithubID:    arg.GithubID,
				GithubLogin: arg.GithubLogin,
				Email:       arg.Email,
				Role:        arg.Role,
				CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			users[u.ID] = u
			usersByGH[u.GithubID] = u
			return u, nil
		},
		GetUserByIDFunc: func(_ context.Context, id uuid.UUID) (gen.User, error) {
			mu.Lock()
			defer mu.Unlock()
			u, ok := users[id]
			if !ok {
				return gen.User{}, pgx.ErrNoRows
			}
			return u, nil
		},
		GetUserByGithubIDFunc: func(_ context.Context, ghID string) (gen.User, error) {
			mu.Lock()
			defer mu.Unlock()
			u, ok := usersByGH[ghID]
			if !ok {
				return gen.User{}, pgx.ErrNoRows
			}
			return u, nil
		},
		CreateTaskFunc: func(_ context.Context, arg gen.CreateTaskParams) (gen.Task, error) {
			mu.Lock()
			defer mu.Unlock()
			task := gen.Task{
				ID:             uuid.New(),
				UserID:         arg.UserID,
				Title:          arg.Title,
				Prompt:         arg.Prompt,
				RepoFullName:   arg.RepoFullName,
				Status:         arg.Status,
				GithubIssueUrl: arg.GithubIssueUrl,
				CreatedAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			tasks[task.ID] = task
			return task, nil
		},
		GetTaskByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Task, error) {
			mu.Lock()
			defer mu.Unlock()
			task, ok := tasks[id]
			if !ok {
				return gen.Task{}, pgx.ErrNoRows
			}
			return task, nil
		},
		UpdateTaskStatusFunc: func(_ context.Context, arg gen.UpdateTaskStatusParams) (gen.Task, error) {
			mu.Lock()
			defer mu.Unlock()
			task := tasks[arg.ID]
			task.Status = arg.Status
			tasks[arg.ID] = task
			return task, nil
		},
		CreateExecutionFunc: func(_ context.Context, arg gen.CreateExecutionParams) (gen.Execution, error) {
			mu.Lock()
			defer mu.Unlock()
			exec := gen.Execution{
				ID:         uuid.New(),
				TaskID:     arg.TaskID,
				WorkflowID: arg.WorkflowID,
				Status:     arg.Status,
				CreatedAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			executions[exec.ID] = exec
			return exec, nil
		},
		GetExecutionByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Execution, error) {
			mu.Lock()
			defer mu.Unlock()
			exec, ok := executions[id]
			if !ok {
				return gen.Execution{}, pgx.ErrNoRows
			}
			return exec, nil
		},
		StartExecutionFunc: func(_ context.Context, id uuid.UUID) (gen.Execution, error) {
			mu.Lock()
			defer mu.Unlock()
			exec := executions[id]
			exec.Status = workflow.StatusRunning
			exec.StartedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			executions[id] = exec
			return exec, nil
		},
		SetExecutionSandboxIDFunc: func(_ context.Context, arg gen.SetExecutionSandboxIDParams) (gen.Execution, error) {
			mu.Lock()
			defer mu.Unlock()
			exec := executions[arg.ID]
			exec.SandboxID = arg.SandboxID
			executions[arg.ID] = exec
			return exec, nil
		},
		UpdateExecutionCurrentStepFunc: func(_ context.Context, arg gen.UpdateExecutionCurrentStepParams) (gen.Execution, error) {
			mu.Lock()
			defer mu.Unlock()
			exec := executions[arg.ID]
			exec.CurrentStep = arg.CurrentStep
			executions[arg.ID] = exec
			return exec, nil
		},
		CompleteExecutionFunc: func(_ context.Context, arg gen.CompleteExecutionParams) (gen.Execution, error) {
			mu.Lock()
			defer mu.Unlock()
			exec := executions[arg.ID]
			exec.Status = arg.Status
			exec.ResultSummary = arg.ResultSummary
			exec.ErrorMessage = arg.ErrorMessage
			exec.PrUrl = arg.PrUrl
			exec.FinishedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			executions[arg.ID] = exec
			return exec, nil
		},
		ListStepsByExecutionFunc: func(_ context.Context, execID uuid.UUID) ([]gen.ExecutionStep, error) {
			mu.Lock()
			defer mu.Unlock()
			var out []gen.ExecutionStep
			for _, id := range stepOrder {
				if s := steps[id]; s.ExecutionID == execID {
					out = append(out, s)
				}
			}
			return out, nil
		},
		CreateExecutionStepFunc: func(_ context.Context, arg gen.CreateExecutionStepParams) (gen.ExecutionStep, error) {
			mu.Lock()
			defer mu.Unlock()
			s := gen.ExecutionStep{
				ID:          uuid.New(),
				ExecutionID: arg.ExecutionID,
				StepOrder:   arg.StepOrder,
				StepID:      arg.StepID,
				Status:      arg.Status,
				CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			steps[s.ID] = s
			stepOrder = append(stepOrder, s.ID)
			return s, nil
		},
		StartExecutionStepFunc: func(_ context.Context, id uuid.UUID) (gen.ExecutionStep, error) {
			mu.Lock()
			defer mu.Unlock()
			s := steps[id]
			s.Status = workflow.StatusRunning
			s.StartedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			steps[id] = s
			return s, nil
		},
		CompleteExecutionStepFunc: func(_ context.Context, arg gen.CompleteExecutionStepParams) (gen.ExecutionStep, error) {
			mu.Lock()
			defer mu.Unlock()
			s := steps[arg.ID]
			s.Status = arg.Status
			s.Output = arg.Output
			s.ErrorMessage = arg.ErrorMessage
			s.FinishedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			steps[arg.ID] = s
			return s, nil
		},
		CreateArtifactFunc: func(_ context.Context, arg gen.CreateArtifactParams) (gen.Artifact, error) {
			mu.Lock()
			defer mu.Unlock()
			rec := gen.Artifact{
				ID:          uuid.New(),
				ExecutionID: arg.ExecutionID,
				StepID:      arg.StepID,
				Type:        arg.Type,
				Name:        arg.Name,
				Path:        arg.Path,
				SizeBytes:   arg.SizeBytes,
				MimeType:    arg.MimeType,
				CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}
			artifacts[rec.ID] = rec
			return rec, nil
		},
		ListArtifactsByExecutionFunc: func(_ context.Context, execID uuid.UUID) ([]gen.Artifact, error) {
			mu.Lock()
			defer mu.Unlock()
			var out []gen.Artifact
			for _, a := range artifacts {
				if a.ExecutionID == execID {
					out = append(out, a)
				}
			}
			return out, nil
		},
		GetArtifactByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Artifact, error) {
			mu.Lock()
			defer mu.Unlock()
			a, ok := artifacts[id]
			if !ok {
				return gen.Artifact{}, pgx.ErrNoRows
			}
			return a, nil
		},
	}

	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}

	tx := &noopTransactor{queries: queries}
	enqueuer := &queue.MockEnqueuer{
		InsertTaskTxFunc: func(_ context.Context, _ pgx.Tx, args queue.ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
			mu.Lock()
			defer mu.Unlock()
			enqueued = append(enqueued, args)
			return &rivertype.JobInsertResult{}, nil
		},
	}

	broker := sse.NewBroker()
	defer broker.Close()
	cancels := workflow.NewCancelRegistry()

	sm := auth.NewSessionManager(cfg.Security, cfg.Auth)
	authMW := auth.NewMiddleware(sm, queries)
	authH := auth.NewHandler(cfg.Auth, cfg.App.Env, sm, queries, &auth.MockGitHubClient{})

	srv := New(
		cfg.Server,
		&mockPinger{},
		authMW,
		authH,
		handler.NewTaskHandler(queries, tx, enqueuer),
		handler.NewExecutionHandler(queries, tx, enqueuer, broker, cancels, artStore),
		handler.NewCredentialHandler(&credential.MockResolver{}),
		handler.NewOrganizationHandler(queries, cfg),
		handler.NewWebhookHandler(cfg.Webhook, queries, tx, enqueuer),
		handler.NewVCSHandler(&vcs.MockDiscoveryProvider{}, &credential.MockResolver{}, false),
	)

	webhookPayload, _ := json.Marshal(map[string]any{
		"action": "assigned",
		"assignee": map[string]any{
			"id":    9000,
			"login": "zesh",
		},
		"repository": map[string]any{
			"full_name": "zeshhq/storefront",
		},
		"issue": map[string]any{
			"number":   99,
			"title":    "Fix checkout button alignment",
			"body":     "Align the checkout button and verify with Playwright.",
			"html_url": "https://github.com/zeshhq/storefront/issues/99",
		},
		"sender": map[string]any{
			"id":    4242,
			"login": "kaviraj",
			"type":  "User",
		},
	})

	mac := hmac.New(sha256.New, []byte(cfg.Webhook.GitHubSecret))
	mac.Write(webhookPayload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	whReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(webhookPayload))
	whReq.Header.Set("X-GitHub-Event", "issues")
	whReq.Header.Set("X-Hub-Signature-256", sig)
	whRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(whRR, whReq)

	if whRR.Code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202: %s", whRR.Code, whRR.Body.String())
	}

	var whResp struct {
		TaskID      uuid.UUID `json:"task_id"`
		ExecutionID uuid.UUID `json:"execution_id"`
	}
	if err := json.Unmarshal(whRR.Body.Bytes(), &whResp); err != nil {
		t.Fatalf("decode webhook response: %v", err)
	}
	if len(enqueued) != 1 || enqueued[0].ExecutionID != whResp.ExecutionID {
		t.Fatalf("expected execution %s to be enqueued, got %+v", whResp.ExecutionID, enqueued)
	}

	screenshotBytes := []byte("\x89PNG\r\n\x1a\ne2e-playwright-screenshot")
	sbMgr := &smokeSandboxManager{
		createFn: func(_ context.Context, _ sandbox.CreateOpts) (sandbox.Sandbox, error) {
			sb := sandbox.NewMockSandbox("e2e-box-1")
			sb.SetOnExec(func(execCtx context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
				joined := strings.Join(cmd, " ")
				switch {
				case strings.Contains(joined, "git clone"):
					_ = sb.WriteFile(execCtx, "/workspace/playwright.config.ts", []byte("export default {};"))
					return &sandbox.ExecResult{ExitCode: 0}, nil
				case strings.Contains(joined, "git remote get-url"):
					return &sandbox.ExecResult{ExitCode: 0, Stdout: "https://github.com/zeshhq/storefront.git\n"}, nil
				case strings.Contains(joined, "git status --porcelain"):
					return &sandbox.ExecResult{ExitCode: 0, Stdout: "M src/Checkout.tsx\n"}, nil
				case strings.Contains(joined, "npx playwright test"):
					_ = sb.WriteFile(execCtx, "/workspace/test-results/checkout.png", screenshotBytes)
					return &sandbox.ExecResult{
						ExitCode: 0,
						Stdout:   `{"stats":{"expected":1,"unexpected":0}}`,
					}, nil
				default:
					return &sandbox.ExecResult{ExitCode: 0}, nil
				}
			})
			return sb, nil
		},
	}

	vcsProvider := &vcs.MockProvider{
		GetCloneAuthFunc: func(_ context.Context, repo string) (vcs.CloneAuth, error) {
			return vcs.CloneAuth{
				CloneURL: "https://github.com/" + repo + ".git",
				Username: "x-access-token",
				Token:    "tok",
			}, nil
		},
		CreatePullRequestFunc: func(_ context.Context, req vcs.PRRequest) (*vcs.PRDetails, error) {
			capturedPR = req
			return &vcs.PRDetails{
				Number:  101,
				HTMLURL: "https://github.com/zeshhq/storefront/pull/101",
				State:   "open",
				Draft:   req.Draft,
			}, nil
		},
	}

	llm := provider.NewMock([]provider.MockStep{{
		Content: "Aligned the checkout button and confirmed layout.",
	}})
	agentFactory := workflow.AgentFactoryFunc(func(context.Context) (workflow.AgentRunner, error) {
		return agent.NewEngine(llm, tool.NewRegistry(), cfg.Agent), nil
	})

	pipeline := workflow.NewPipeline(
		queries,
		sbMgr,
		vcsProvider,
		agentFactory,
		artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
		workflow.WithCancelRegistry(cancels),
	)

	if err := pipeline.Execute(ctx, whResp.ExecutionID); err != nil {
		t.Fatalf("pipeline.Execute() error = %v", err)
	}

	if capturedPR.IssueNumber != 99 {
		t.Fatalf("PR IssueNumber = %d, want 99", capturedPR.IssueNumber)
	}
	if !strings.Contains(capturedPR.Body, "Playwright") {
		t.Fatalf("expected PR body to include Playwright verification summary, got:\n%s", capturedPR.Body)
	}

	loginRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRR, httptest.NewRequest(http.MethodPost, "/api/v1/auth/dev/login", nil))
	if loginRR.Code != http.StatusOK {
		t.Fatalf("dev login status = %d, want 200", loginRR.Code)
	}
	cookies := loginRR.Result().Cookies()

	execReq := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+whResp.ExecutionID.String(), nil)
	for _, c := range cookies {
		execReq.AddCookie(c)
	}
	execRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(execRR, execReq)
	if execRR.Code != http.StatusOK {
		t.Fatalf("GET execution status = %d, want 200: %s", execRR.Code, execRR.Body.String())
	}

	var execResp struct {
		Execution struct {
			Status string  `json:"status"`
			PRURL  *string `json:"pr_url"`
		} `json:"execution"`
		Artifacts []struct {
			ID   uuid.UUID `json:"id"`
			Type string    `json:"type"`
			Name string    `json:"name"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(execRR.Body.Bytes(), &execResp); err != nil {
		t.Fatalf("decode execution response: %v", err)
	}
	if execResp.Execution.Status != workflow.StatusCompleted {
		t.Fatalf("execution status = %q, want completed", execResp.Execution.Status)
	}
	if execResp.Execution.PRURL == nil || *execResp.Execution.PRURL != "https://github.com/zeshhq/storefront/pull/101" {
		t.Fatalf("unexpected pr_url: %v", execResp.Execution.PRURL)
	}

	var screenshotID uuid.UUID
	for _, a := range execResp.Artifacts {
		if a.Type == artifact.TypeScreenshot {
			screenshotID = a.ID
		}
	}
	if screenshotID == uuid.Nil {
		t.Fatalf("expected screenshot artifact in execution response, got %+v", execResp.Artifacts)
	}

	artReq := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/"+screenshotID.String(), nil)
	for _, c := range cookies {
		artReq.AddCookie(c)
	}
	artRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(artRR, artReq)
	if artRR.Code != http.StatusOK {
		t.Fatalf("GET artifact status = %d, want 200", artRR.Code)
	}
	if ct := artRR.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("artifact Content-Type = %q, want image/png", ct)
	}
	if !bytes.Equal(artRR.Body.Bytes(), screenshotBytes) {
		t.Fatalf("artifact body mismatch")
	}
}
