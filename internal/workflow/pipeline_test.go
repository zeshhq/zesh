package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	"github.com/zeshhq/zesh/internal/sandbox"
)

type pipelineHarness struct {
	mu          sync.Mutex
	task        gen.Task
	execution   gen.Execution
	steps       map[uuid.UUID]gen.ExecutionStep
	stepOrder   []uuid.UUID
	artifacts   []gen.Artifact
	artStore    artifact.Store
	queries     *db.MockQuerier
	sandboxes   *customSandboxManager
	vcsProvider *vcs.MockProvider
}

func newPipelineHarness(t *testing.T) *pipelineHarness {
	t.Helper()

	taskID := uuid.New()
	execID := uuid.New()
	userID := uuid.New()

	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}

	h := &pipelineHarness{
		task: gen.Task{
			ID:             taskID,
			UserID:         userID,
			Title:          "Fix nil pointer in handler",
			Prompt:         "Add nil check and unit test",
			RepoFullName:   "zeshhq/demo",
			Status:         StatusPending,
			GithubIssueUrl: pgtype.Text{String: "https://github.com/zeshhq/demo/issues/42", Valid: true},
		},
		execution: gen.Execution{
			ID:         execID,
			TaskID:     taskID,
			WorkflowID: "code-to-pr",
			Status:     StatusPending,
		},
		steps:    make(map[uuid.UUID]gen.ExecutionStep),
		artStore: artStore,
	}
	h.sandboxes = &customSandboxManager{
		createFn: func(_ context.Context, _ sandbox.CreateOpts) (sandbox.Sandbox, error) {
			sb := sandbox.NewMockSandbox("mock-sandbox-1")
			sb.SetOnExec(func(_ context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
				switch strings.Join(cmd, " ") {
				case "git status --porcelain":
					return &sandbox.ExecResult{ExitCode: 0, Stdout: "M handler.go\n"}, nil
				case "git remote get-url origin":
					return &sandbox.ExecResult{ExitCode: 0, Stdout: "https://github.com/zeshhq/demo.git\n"}, nil
				default:
					return &sandbox.ExecResult{ExitCode: 0}, nil
				}
			})
			return sb, nil
		},
	}

	h.queries = &db.MockQuerier{
		GetExecutionByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Execution, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if id != h.execution.ID {
				return gen.Execution{}, errors.New("execution not found")
			}
			return h.execution, nil
		},
		GetTaskByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Task, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if id != h.task.ID {
				return gen.Task{}, errors.New("task not found")
			}
			return h.task, nil
		},
		StartExecutionFunc: func(_ context.Context, id uuid.UUID) (gen.Execution, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.execution.Status = StatusRunning
			h.execution.StartedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			return h.execution, nil
		},
		UpdateTaskStatusFunc: func(_ context.Context, arg gen.UpdateTaskStatusParams) (gen.Task, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.task.Status = arg.Status
			return h.task, nil
		},
		UpdateExecutionCurrentStepFunc: func(_ context.Context, arg gen.UpdateExecutionCurrentStepParams) (gen.Execution, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.execution.CurrentStep = arg.CurrentStep
			return h.execution, nil
		},
		SetExecutionSandboxIDFunc: func(_ context.Context, arg db.SetExecutionSandboxIDParamsWrapper) (gen.Execution, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.execution.SandboxID = arg.SandboxID
			return h.execution, nil
		},
		CompleteExecutionFunc: func(_ context.Context, arg gen.CompleteExecutionParams) (gen.Execution, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.execution.Status = arg.Status
			h.execution.ResultSummary = arg.ResultSummary
			h.execution.ErrorMessage = arg.ErrorMessage
			h.execution.PrUrl = arg.PrUrl
			h.execution.FinishedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			return h.execution, nil
		},
		ListStepsByExecutionFunc: func(_ context.Context, executionID uuid.UUID) ([]gen.ExecutionStep, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			out := make([]gen.ExecutionStep, 0, len(h.stepOrder))
			for _, id := range h.stepOrder {
				s := h.steps[id]
				if s.ExecutionID == executionID {
					out = append(out, s)
				}
			}
			return out, nil
		},
		CreateExecutionStepFunc: func(_ context.Context, arg gen.CreateExecutionStepParams) (gen.ExecutionStep, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			s := gen.ExecutionStep{
				ID:          uuid.New(),
				ExecutionID: arg.ExecutionID,
				StepOrder:   arg.StepOrder,
				StepID:      arg.StepID,
				Status:      arg.Status,
			}
			h.steps[s.ID] = s
			h.stepOrder = append(h.stepOrder, s.ID)
			return s, nil
		},
		StartExecutionStepFunc: func(_ context.Context, id uuid.UUID) (gen.ExecutionStep, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			s := h.steps[id]
			s.Status = StatusRunning
			s.StartedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			h.steps[id] = s
			return s, nil
		},
		CompleteExecutionStepFunc: func(_ context.Context, arg gen.CompleteExecutionStepParams) (gen.ExecutionStep, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			s := h.steps[arg.ID]
			s.Status = arg.Status
			s.Output = arg.Output
			s.ErrorMessage = arg.ErrorMessage
			s.FinishedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
			h.steps[arg.ID] = s
			return s, nil
		},
		CreateArtifactFunc: func(_ context.Context, arg gen.CreateArtifactParams) (gen.Artifact, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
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
			h.artifacts = append(h.artifacts, rec)
			return rec, nil
		},
	}

	h.vcsProvider = &vcs.MockProvider{
		GetCloneAuthFunc: func(_ context.Context, repo string) (vcs.CloneAuth, error) {
			return vcs.CloneAuth{
				CloneURL: "https://github.com/" + repo + ".git",
				Username: "x-access-token",
				Token:    "super-secret-vcs-token",
			}, nil
		},
		CreatePullRequestFunc: func(_ context.Context, req vcs.PRRequest) (*vcs.PRDetails, error) {
			return &vcs.PRDetails{
				Number:  77,
				URL:     "https://api.github.com/repos/zeshhq/demo/pulls/77",
				HTMLURL: "https://github.com/zeshhq/demo/pull/77",
				State:   "open",
				Draft:   req.Draft,
			}, nil
		},
	}

	return h
}

func (h *pipelineHarness) stepByID(stepID string) (gen.ExecutionStep, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.steps {
		if s.StepID == stepID {
			return s, true
		}
	}
	return gen.ExecutionStep{}, false
}

func TestNewPipeline_PanicsOnNilDeps(t *testing.T) {
	q := &db.MockQuerier{}
	sm := sandbox.NewMockManager()
	vp := &vcs.MockProvider{}
	af := AgentFactoryFunc(func(context.Context) (AgentRunner, error) { return nil, nil })
	as, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}

	assertPanics := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic, got nil", name)
			}
		}()
		fn()
	}

	assertPanics("nil queries", func() {
		NewPipeline(nil, sm, vp, af, as, config.SandboxConfig{}, config.AgentConfig{}, config.WorkflowConfig{})
	})
	assertPanics("nil sandboxes", func() {
		NewPipeline(q, nil, vp, af, as, config.SandboxConfig{}, config.AgentConfig{}, config.WorkflowConfig{})
	})
	assertPanics("nil vcs", func() {
		NewPipeline(q, sm, nil, af, as, config.SandboxConfig{}, config.AgentConfig{}, config.WorkflowConfig{})
	})
	assertPanics("nil agent factory", func() {
		NewPipeline(q, sm, vp, nil, as, config.SandboxConfig{}, config.AgentConfig{}, config.WorkflowConfig{})
	})
	assertPanics("nil artifact store", func() {
		NewPipeline(q, sm, vp, af, nil, config.SandboxConfig{}, config.AgentConfig{}, config.WorkflowConfig{})
	})
}

func TestCredentialAgentFactory_Build(t *testing.T) {
	ctx := context.Background()

	t.Run("resolves org credential from store", func(t *testing.T) {
		creds := &credential.MockResolver{
			ResolveOrgSecretFunc: func(_ context.Context, p string) (string, error) {
				if p != credential.ProviderGemini {
					t.Fatalf("unexpected provider %q", p)
				}
				return "db-gemini-key", nil
			},
		}
		factory := NewCredentialAgentFactory(config.AgentConfig{
			Provider:      "gemini",
			Model:         "gemini-3.8-flash",
			MaxIterations: 5,
		}, creds)

		runner, err := factory.Build(ctx)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if runner == nil {
			t.Fatal("expected non-nil runner")
		}
	})

	t.Run("falls back to config API key", func(t *testing.T) {
		creds := &credential.MockResolver{}
		factory := NewCredentialAgentFactory(config.AgentConfig{
			Provider:      "gemini",
			Model:         "gemini-3.8-flash",
			APIKey:        "env-gemini-key",
			MaxIterations: 5,
		}, creds)

		runner, err := factory.Build(ctx)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if runner == nil {
			t.Fatal("expected non-nil runner")
		}
	})

	t.Run("errors when no key is configured", func(t *testing.T) {
		creds := &credential.MockResolver{}
		factory := NewCredentialAgentFactory(config.AgentConfig{
			Provider: "gemini",
			Model:    "gemini-3.8-flash",
		}, creds)

		if _, err := factory.Build(ctx); err == nil {
			t.Fatal("expected error when no API key is configured")
		}
	})

	t.Run("errors on unsupported provider", func(t *testing.T) {
		creds := &credential.MockResolver{
			ResolveOrgSecretFunc: func(context.Context, string) (string, error) {
				return "some-key", nil
			},
		}
		factory := NewCredentialAgentFactory(config.AgentConfig{
			Provider: "unknown-llm",
			Model:    "model-x",
		}, creds)

		if _, err := factory.Build(ctx); err == nil {
			t.Fatal("expected error for unsupported provider")
		}
	})
}

func TestPipeline_Execute_HappyPathWithVerification(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	var capturedPR vcs.PRRequest
	h.vcsProvider.CreatePullRequestFunc = func(_ context.Context, req vcs.PRRequest) (*vcs.PRDetails, error) {
		capturedPR = req
		return &vcs.PRDetails{
			Number:  101,
			HTMLURL: "https://github.com/zeshhq/demo/pull/101",
			State:   "open",
			Draft:   req.Draft,
		}, nil
	}

	llm := provider.NewMock([]provider.MockStep{
		{
			Content: "Let me inspect the repository first.",
			ToolCalls: []provider.ToolCall{
				{ID: "call-1", Name: "file_list", Args: json.RawMessage(`{"path":"."}`)},
			},
		},
		{
			Content: "Fixed the nil pointer and verified all unit tests pass.",
		},
	})

	cfg := config.DefaultConfig()
	cfg.Workflow.VerifyCommand = "go test ./..."
	cfg.Workflow.DraftPR = true

	agentFactory := AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
		return agent.NewEngine(llm, tool.NewRegistry(), cfg.Agent), nil
	})

	var events []agent.Event
	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		agentFactory,
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
		WithEventListener(func(ev agent.Event) { events = append(events, ev) }),
	)

	// Intercept sandbox creation to configure git status and test command output.
	if err := p.Execute(ctx, h.execution.ID); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if h.execution.Status != StatusCompleted {
		t.Fatalf("expected execution status completed, got %s (err=%q)", h.execution.Status, h.execution.ErrorMessage.String)
	}
	if h.task.Status != StatusCompleted {
		t.Fatalf("expected task status completed, got %s", h.task.Status)
	}
	if h.execution.PrUrl.String != "https://github.com/zeshhq/demo/pull/101" {
		t.Fatalf("unexpected PR URL: %q", h.execution.PrUrl.String)
	}
	if capturedPR.IssueNumber != 42 || !capturedPR.Draft {
		t.Fatalf("expected PR IssueNumber=42 and Draft=true, got %+v", capturedPR)
	}
	if len(events) == 0 {
		t.Fatal("expected agent events to be forwarded to listener")
	}

	runAgentStep, ok := h.stepByID(StepRunAgent)
	if !ok {
		t.Fatalf("missing %s step", StepRunAgent)
	}
	var agentOut struct {
		Iterations int `json:"iterations"`
		Steps      []struct {
			Iteration      int   `json:"iteration"`
			LLMDurationMs  int64 `json:"llm_duration_ms"`
			ToolDurationMs int64 `json:"tool_duration_ms"`
			DurationMs     int64 `json:"duration_ms"`
			ToolCalls      []struct {
				Name string `json:"name"`
			} `json:"tool_calls"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(runAgentStep.Output, &agentOut); err != nil {
		t.Fatalf("unmarshal run_agent output: %v", err)
	}
	if len(agentOut.Steps) != 2 {
		t.Fatalf("expected 2 persisted agent steps, got %d (%s)", len(agentOut.Steps), string(runAgentStep.Output))
	}
	if len(agentOut.Steps[0].ToolCalls) != 1 || agentOut.Steps[0].ToolCalls[0].Name != "file_list" {
		t.Fatalf("expected persisted tool_calls on step 1, got %+v", agentOut.Steps[0].ToolCalls)
	}

	expectedSteps := []string{
		StepCreateBox,
		StepCheckoutCode,
		StepRunAgent,
		StepVerifyChanges,
		StepCreatePR,
		StepCleanup,
	}
	for _, id := range expectedSteps {
		step, ok := h.stepByID(id)
		if !ok {
			t.Fatalf("missing step %q", id)
		}
		if step.Status != StatusCompleted {
			t.Fatalf("expected step %q completed, got %s (err=%q)", id, step.Status, step.ErrorMessage.String)
		}
		if strings.Contains(string(step.Output), "super-secret-vcs-token") {
			t.Fatalf("step %q output leaked secret token", id)
		}
	}
	if strings.Contains(string(h.execution.ResultSummary), "super-secret-vcs-token") {
		t.Fatal("execution result_summary leaked secret token")
	}

	sandboxes := h.sandboxes.all
	if len(sandboxes) != 1 || !sandboxes[0].IsStopped() {
		t.Fatalf("expected 1 stopped sandbox, got %d", len(sandboxes))
	}
}

func TestPipeline_Execute_SkipsVerifyWhenEmpty(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	llm := provider.NewMock([]provider.MockStep{{Content: "Done."}})
	cfg := config.DefaultConfig()
	cfg.Workflow.VerifyCommand = ""

	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
			return agent.NewEngine(llm, tool.NewRegistry(), cfg.Agent), nil
		}),
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	if err := p.Execute(ctx, h.execution.ID); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	verifyStep, ok := h.stepByID(StepVerifyChanges)
	if !ok || verifyStep.Status != StatusSkipped {
		t.Fatalf("expected verify_changes step skipped, got %+v (ok=%v)", verifyStep, ok)
	}
}

func TestPipeline_Execute_VerificationFailureTearsDownSandboxAndHaltsPR(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	prCalled := false
	h.vcsProvider.CreatePullRequestFunc = func(_ context.Context, req vcs.PRRequest) (*vcs.PRDetails, error) {
		prCalled = true
		return &vcs.PRDetails{}, nil
	}

	failingSandboxMgr := &customSandboxManager{
		createFn: func(ctx context.Context, opts sandbox.CreateOpts) (sandbox.Sandbox, error) {
			sb := sandbox.NewMockSandbox("verify-fail-box")
			sb.SetOnExec(func(_ context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
				if len(cmd) >= 3 && cmd[0] == "sh" && strings.Contains(cmd[2], "go test") {
					return &sandbox.ExecResult{ExitCode: 1, Stderr: "FAIL: TestBroken"}, nil
				}
				return &sandbox.ExecResult{ExitCode: 0}, nil
			})
			return sb, nil
		},
	}

	llm := provider.NewMock([]provider.MockStep{{Content: "Applied fix."}})
	cfg := config.DefaultConfig()
	cfg.Workflow.VerifyCommand = "go test ./..."

	p := NewPipeline(
		h.queries,
		failingSandboxMgr,
		h.vcsProvider,
		AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
			return agent.NewEngine(llm, tool.NewRegistry(), cfg.Agent), nil
		}),
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	err := p.Execute(ctx, h.execution.ID)
	if err == nil {
		t.Fatal("expected Execute to fail when verification fails")
	}
	if prCalled {
		t.Fatal("PR creation must not run after verification failure")
	}
	if h.execution.Status != StatusFailed {
		t.Fatalf("expected execution status failed, got %s", h.execution.Status)
	}
	if !strings.Contains(h.execution.ErrorMessage.String, "TestBroken") {
		t.Fatalf("expected diagnostic error message with TestBroken, got %q", h.execution.ErrorMessage.String)
	}

	verifyStep, _ := h.stepByID(StepVerifyChanges)
	if verifyStep.Status != StatusFailed {
		t.Fatalf("expected verify_changes failed, got %s", verifyStep.Status)
	}
	prStep, _ := h.stepByID(StepCreatePR)
	if prStep.Status != StatusSkipped {
		t.Fatalf("expected create_pull_request skipped, got %s", prStep.Status)
	}
	cleanupStep, _ := h.stepByID(StepCleanup)
	if cleanupStep.Status != StatusCompleted {
		t.Fatalf("expected cleanup completed, got %s", cleanupStep.Status)
	}
	if !failingSandboxMgr.last.IsStopped() {
		t.Fatal("expected sandbox to be stopped on verification failure")
	}
}

func TestPipeline_Execute_PanicRecoveryRunsCleanup(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	cfg := config.DefaultConfig()
	panickingFactory := AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
		return agentRunnerFunc(func(context.Context, agent.RunRequest) *agent.RunResult {
			panic("unexpected nil dereference in agent")
		}), nil
	})

	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		panickingFactory,
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	err := p.Execute(ctx, h.execution.ID)
	if err == nil || !strings.Contains(err.Error(), "pipeline panic") {
		t.Fatalf("expected panic error, got %v", err)
	}
	if h.execution.Status != StatusFailed {
		t.Fatalf("expected execution status failed, got %s", h.execution.Status)
	}

	agentStep, _ := h.stepByID(StepRunAgent)
	if agentStep.Status != StatusFailed {
		t.Fatalf("expected run_agent step failed after panic, got %s", agentStep.Status)
	}
	cleanupStep, _ := h.stepByID(StepCleanup)
	if cleanupStep.Status != StatusCompleted {
		t.Fatalf("expected cleanup step completed after panic, got %s", cleanupStep.Status)
	}
	sandboxes := h.sandboxes.all
	if len(sandboxes) != 1 || !sandboxes[0].IsStopped() {
		t.Fatal("expected sandbox to be destroyed after panic")
	}
}

func TestPipeline_Execute_ContextCancellationRunsDetachedCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	h := newPipelineHarness(t)

	cfg := config.DefaultConfig()
	cancellingFactory := AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
		return agentRunnerFunc(func(runCtx context.Context, _ agent.RunRequest) *agent.RunResult {
			cancel()
			<-runCtx.Done()
			return &agent.RunResult{
				Status: agent.RunStatusFailed,
				Error:  runCtx.Err().Error(),
			}
		}), nil
	})

	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		cancellingFactory,
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	err := p.Execute(ctx, h.execution.ID)
	if err == nil {
		t.Fatal("expected error on cancelled execution")
	}
	if h.execution.Status != StatusCancelled && h.execution.Status != StatusFailed {
		t.Fatalf("expected terminal cancelled/failed status, got %s", h.execution.Status)
	}

	cleanupStep, _ := h.stepByID(StepCleanup)
	if cleanupStep.Status != StatusCompleted {
		t.Fatalf("expected cleanup step completed despite cancelled ctx, got %s", cleanupStep.Status)
	}
	sandboxes := h.sandboxes.all
	if len(sandboxes) != 1 || !sandboxes[0].IsStopped() {
		t.Fatal("expected sandbox stopped despite cancelled ctx")
	}
}

func TestPipeline_Execute_SkipsAlreadyTerminalExecution(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)
	h.execution.Status = StatusCompleted

	cfg := config.DefaultConfig()
	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
			t.Fatal("agent factory should not be called for completed execution")
			return nil, nil
		}),
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	if err := p.Execute(ctx, h.execution.ID); err != nil {
		t.Fatalf("expected nil error for terminal execution, got %v", err)
	}
	if len(h.sandboxes.all) != 0 {
		t.Fatal("expected no sandbox created for already completed execution")
	}
}

func TestPipeline_Execute_CreateBoxStartFailureStillStopsSandbox(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	startFailMgr := &customSandboxManager{
		createFn: func(_ context.Context, _ sandbox.CreateOpts) (sandbox.Sandbox, error) {
			return &startFailingSandbox{MockSandbox: sandbox.NewMockSandbox("start-fail-box")}, nil
		},
	}

	cfg := config.DefaultConfig()
	p := NewPipeline(
		h.queries,
		startFailMgr,
		h.vcsProvider,
		AgentFactoryFunc(func(context.Context) (AgentRunner, error) { return nil, nil }),
		h.artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	err := p.Execute(ctx, h.execution.ID)
	if err == nil || !strings.Contains(err.Error(), "start sandbox") {
		t.Fatalf("expected start sandbox error, got %v", err)
	}
	if !startFailMgr.stoppedAny {
		t.Fatal("expected cleanup to stop sandbox even when Start failed")
	}
	cleanupStep, _ := h.stepByID(StepCleanup)
	if cleanupStep.Status != StatusCompleted {
		t.Fatalf("expected cleanup step completed, got %s", cleanupStep.Status)
	}
}

func TestParseIssueNumber(t *testing.T) {
	cases := []struct {
		url  string
		want int
	}{
		{"https://github.com/zeshhq/zesh/issues/42", 42},
		{"https://github.com/zeshhq/zesh/issues/7/", 7},
		{"https://github.com/zeshhq/zesh/pull/7", 0},
		{"not-a-url", 0},
		{"", 0},
	}
	for _, tc := range cases {
		if got := parseIssueNumber(tc.url); got != tc.want {
			t.Errorf("parseIssueNumber(%q) = %d, want %d", tc.url, got, tc.want)
		}
	}
}

func TestPipeline_EmitsPipelineAndAgentEvents(t *testing.T) {
	h := newPipelineHarness(t)

	var (
		mu     sync.Mutex
		events []Event
	)

	factory := AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
		return agentRunnerFunc(func(_ context.Context, req agent.RunRequest) *agent.RunResult {
			if req.EventListener != nil {
				req.EventListener(agent.Event{
					Type:      agent.EventThought,
					Iteration: 1,
					Timestamp: time.Now(),
					Thought:   "Inspecting handler",
				})
			}
			return &agent.RunResult{
				Status:      agent.RunStatusSucceeded,
				FinalAnswer: "Done",
				Iterations:  1,
			}
		}), nil
	})

	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		factory,
		h.artStore,
		config.SandboxConfig{RunnerImage: "zesh/runner-base:latest", Timeout: time.Minute},
		config.AgentConfig{Timeout: time.Minute},
		config.WorkflowConfig{DraftPR: true, CleanupTimeout: 5 * time.Second},
		WithPipelineEventListener(func(ev Event) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, ev)
		}),
	)

	if err := p.Execute(context.Background(), h.execution.ID); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	seen := make(map[string]bool)
	for _, ev := range events {
		if ev.ExecutionID != h.execution.ID {
			t.Fatalf("unexpected execution_id %s in event %+v", ev.ExecutionID, ev)
		}
		seen[ev.Type] = true
	}

	for _, want := range []string{"execution.started", "step.started", "step.completed", "agent.thought", "execution.completed"} {
		if !seen[want] {
			t.Errorf("expected event type %q to be emitted, got %v", want, seen)
		}
	}
}

func TestPipeline_CancelRegistryInterruptsExecution(t *testing.T) {
	h := newPipelineHarness(t)
	reg := NewCancelRegistry()

	started := make(chan struct{})
	factory := AgentFactoryFunc(func(context.Context) (AgentRunner, error) {
		return agentRunnerFunc(func(ctx context.Context, _ agent.RunRequest) *agent.RunResult {
			close(started)
			<-ctx.Done()
			return &agent.RunResult{
				Status: agent.RunStatusFailed,
				Error:  ctx.Err().Error(),
			}
		}), nil
	})

	p := NewPipeline(
		h.queries,
		h.sandboxes,
		h.vcsProvider,
		factory,
		h.artStore,
		config.SandboxConfig{RunnerImage: "zesh/runner-base:latest", Timeout: time.Minute},
		config.AgentConfig{Timeout: time.Minute},
		config.WorkflowConfig{CleanupTimeout: 5 * time.Second},
		WithCancelRegistry(reg),
	)

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Execute(context.Background(), h.execution.ID)
	}()

	select {
	case <-started:
	case err := <-errCh:
		t.Fatalf("Execute exited before agent started: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for agent to start")
	}
	if ok := reg.Cancel(h.execution.ID); !ok {
		t.Fatal("expected CancelRegistry.Cancel to find active execution")
	}

	if err := <-errCh; err == nil {
		t.Fatal("expected Execute to return cancellation error")
	}

	if h.execution.Status != StatusCancelled {
		t.Fatalf("expected execution status cancelled, got %s", h.execution.Status)
	}
	if reg.Cancel(h.execution.ID) {
		t.Fatal("expected execution to be unregistered after Execute exits")
	}
}

type startFailingSandbox struct {
	*sandbox.MockSandbox
	onStop func()
}

func (s *startFailingSandbox) Start(context.Context) error {
	return errors.New("docker daemon failed to start container")
}

func (s *startFailingSandbox) Stop(ctx context.Context) error {
	if s.onStop != nil {
		s.onStop()
	}
	return s.MockSandbox.Stop(ctx)
}

type agentRunnerFunc func(ctx context.Context, req agent.RunRequest) *agent.RunResult

func (f agentRunnerFunc) Run(ctx context.Context, req agent.RunRequest) *agent.RunResult {
	return f(ctx, req)
}

type customSandboxManager struct {
	mu         sync.Mutex
	createFn   func(ctx context.Context, opts sandbox.CreateOpts) (sandbox.Sandbox, error)
	last       *sandbox.MockSandbox
	all        []*sandbox.MockSandbox
	stoppedAny bool
}

func (m *customSandboxManager) Create(ctx context.Context, opts sandbox.CreateOpts) (sandbox.Sandbox, error) {
	sb, err := m.createFn(ctx, opts)
	if err != nil {
		return nil, err
	}
	if sf, ok := sb.(*startFailingSandbox); ok {
		sf.onStop = func() {
			m.mu.Lock()
			m.stoppedAny = true
			m.mu.Unlock()
		}
	}
	if mock, ok := sb.(*sandbox.MockSandbox); ok {
		m.mu.Lock()
		m.last = mock
		m.all = append(m.all, mock)
		m.mu.Unlock()
	}
	return sb, nil
}

func (m *customSandboxManager) Close() error { return nil }
