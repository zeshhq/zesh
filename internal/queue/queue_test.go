package queue

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	"github.com/zeshhq/zesh/internal/sandbox"
	"github.com/zeshhq/zesh/internal/workflow"
)

func TestExecuteTaskArgs(t *testing.T) {
	args := ExecuteTaskArgs{
		TaskID:      uuid.New(),
		ExecutionID: uuid.New(),
		WorkflowID:  "code-to-pr",
	}

	if args.Kind() != KindExecuteTask {
		t.Fatalf("expected kind %q, got %q", KindExecuteTask, args.Kind())
	}
	if opts := args.InsertOpts(); opts.MaxAttempts != 1 {
		t.Fatalf("expected MaxAttempts=1, got %d", opts.MaxAttempts)
	}
	if err := args.Validate(); err != nil {
		t.Fatalf("expected valid args, got %v", err)
	}

	if err := (ExecuteTaskArgs{ExecutionID: uuid.New()}).Validate(); !errors.Is(err, ErrInvalidJobArgs) {
		t.Fatalf("expected ErrInvalidJobArgs for nil task_id, got %v", err)
	}
	if err := (ExecuteTaskArgs{TaskID: uuid.New()}).Validate(); !errors.Is(err, ErrInvalidJobArgs) {
		t.Fatalf("expected ErrInvalidJobArgs for nil execution_id, got %v", err)
	}
}

func TestExecuteTaskWorker_Work(t *testing.T) {
	t.Run("panics on nil runner", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic on nil runner")
			}
		}()
		NewExecuteTaskWorker(nil, time.Minute)
	})

	t.Run("timeout returns configured duration or fallback", func(t *testing.T) {
		w := NewExecuteTaskWorker(runnerFunc(func(context.Context, uuid.UUID) error { return nil }), 12*time.Minute)
		if w.Timeout(nil) != 12*time.Minute {
			t.Fatalf("expected 12m timeout, got %v", w.Timeout(nil))
		}
		wDefault := NewExecuteTaskWorker(runnerFunc(func(context.Context, uuid.UUID) error { return nil }), 0)
		if wDefault.Timeout(nil) != 45*time.Minute {
			t.Fatalf("expected 45m default timeout, got %v", wDefault.Timeout(nil))
		}
	})

	t.Run("delegates execution id to pipeline runner", func(t *testing.T) {
		execID := uuid.New()
		var gotExecID uuid.UUID
		w := NewExecuteTaskWorker(runnerFunc(func(_ context.Context, id uuid.UUID) error {
			gotExecID = id
			return nil
		}), time.Minute)

		job := &river.Job[ExecuteTaskArgs]{
			JobRow: &rivertype.JobRow{ID: 1},
			Args: ExecuteTaskArgs{
				TaskID:      uuid.New(),
				ExecutionID: execID,
			},
		}
		if err := w.Work(context.Background(), job); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotExecID != execID {
			t.Fatalf("expected execution_id %s, got %s", execID, gotExecID)
		}
	})

	t.Run("cancels invalid job args without retrying", func(t *testing.T) {
		w := NewExecuteTaskWorker(runnerFunc(func(context.Context, uuid.UUID) error {
			t.Fatal("runner must not be invoked on invalid args")
			return nil
		}), time.Minute)

		job := &river.Job[ExecuteTaskArgs]{
			JobRow: &rivertype.JobRow{ID: 2},
			Args:   ExecuteTaskArgs{},
		}
		err := w.Work(context.Background(), job)
		if !errors.Is(err, ErrInvalidJobArgs) {
			t.Fatalf("expected ErrInvalidJobArgs, got %v", err)
		}
		var cancelErr *rivertype.JobCancelError
		if !errors.As(err, &cancelErr) {
			t.Fatalf("expected rivertype.JobCancelError, got %T (%v)", err, err)
		}
	})

	t.Run("propagates pipeline errors", func(t *testing.T) {
		boom := errors.New("sandbox boom")
		w := NewExecuteTaskWorker(runnerFunc(func(context.Context, uuid.UUID) error {
			return boom
		}), time.Minute)

		job := &river.Job[ExecuteTaskArgs]{
			JobRow: &rivertype.JobRow{ID: 3},
			Args: ExecuteTaskArgs{
				TaskID:      uuid.New(),
				ExecutionID: uuid.New(),
			},
		}
		if err := w.Work(context.Background(), job); !errors.Is(err, boom) {
			t.Fatalf("expected boom error, got %v", err)
		}
	})
}

func TestMockEnqueuer(t *testing.T) {
	var called bool
	mock := &MockEnqueuer{
		InsertTaskTxFunc: func(_ context.Context, _ pgx.Tx, args ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
			called = true
			return &rivertype.JobInsertResult{}, nil
		},
	}

	if _, err := mock.InsertTask(context.Background(), ExecuteTaskArgs{}); err != nil {
		t.Fatalf("unexpected InsertTask error: %v", err)
	}
	if _, err := mock.InsertTaskTx(context.Background(), nil, ExecuteTaskArgs{}); err != nil {
		t.Fatalf("unexpected InsertTaskTx error: %v", err)
	}
	if !called {
		t.Fatal("expected InsertTaskTxFunc to be called")
	}
}

func TestLiveQueueAndPipelineIntegration(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://zesh:zesh_dev@localhost:5432/zesh?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	database, err := db.New(ctx, config.DatabaseConfig{
		URL:             dbURL,
		MaxConns:        5,
		MinConns:        1,
		MaxConnIdleTime: time.Minute,
	})
	if err != nil {
		t.Skipf("skipping live River + Postgres test (postgres unavailable at %s): %v", dbURL, err)
		return
	}
	defer database.Close()

	cfg := config.DefaultConfig()
	cfg.Queue.MaxWorkers = 2
	cfg.Queue.SoftStopTimeout = 5 * time.Second
	cfg.Workflow.VerifyCommand = "echo ok"

	sandboxes := &liveTestSandboxManager{}
	vcsProvider := &vcs.MockProvider{
		GetCloneAuthFunc: func(_ context.Context, repo string) (vcs.CloneAuth, error) {
			return vcs.CloneAuth{
				CloneURL: "https://github.com/" + repo + ".git",
				Username: "x-access-token",
				Token:    "live-test-token",
			}, nil
		},
		CreatePullRequestFunc: func(_ context.Context, req vcs.PRRequest) (*vcs.PRDetails, error) {
			return &vcs.PRDetails{
				Number:  12,
				HTMLURL: "https://github.com/zeshhq/live-test/pull/12",
				State:   "open",
				Draft:   req.Draft,
			}, nil
		},
	}

	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	llm := provider.NewMock([]provider.MockStep{{Content: "Implemented requested change."}})
	pipeline := workflow.NewPipeline(
		database.Queries(),
		sandboxes,
		vcsProvider,
		workflow.AgentFactoryFunc(func(context.Context) (workflow.AgentRunner, error) {
			return agent.NewEngine(llm, tool.NewRegistry(), cfg.Agent), nil
		}),
		artStore,
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	client, err := New(ctx, cfg.Queue, database.Pool(), pipeline, WithTestOnly(true))
	if err != nil {
		t.Fatalf("queue.New failed: %v", err)
	}

	completedCh, cancelSub := client.River().Subscribe(river.EventKindJobCompleted)
	defer cancelSub()

	if err := client.Start(ctx); err != nil {
		t.Fatalf("client.Start failed: %v", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = client.Stop(stopCtx)
	}()

	user, err := database.Queries().CreateUser(ctx, gen.CreateUserParams{
		GithubID:    "gh-m5-" + uuid.NewString(),
		GithubLogin: "m5-tester",
		Role:        "owner",
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Verify transactional outbox rollback drops both domain records and River job.
	rollbackMarker := errors.New("intentional rollback")
	var rolledBackExecID uuid.UUID
	err = database.WithPgxTx(ctx, func(tx pgx.Tx, q gen.Querier) error {
		task, err := q.CreateTask(ctx, gen.CreateTaskParams{
			UserID:       user.ID,
			Title:        "Rollback Task",
			Prompt:       "Should not persist",
			RepoFullName: "zeshhq/live-test",
			Status:       workflow.StatusPending,
		})
		if err != nil {
			return err
		}
		exec, err := q.CreateExecution(ctx, gen.CreateExecutionParams{
			TaskID:     task.ID,
			WorkflowID: "code-to-pr",
			Status:     workflow.StatusPending,
		})
		if err != nil {
			return err
		}
		rolledBackExecID = exec.ID
		if _, err := client.InsertTaskTx(ctx, tx, ExecuteTaskArgs{
			TaskID:      task.ID,
			ExecutionID: exec.ID,
			WorkflowID:  "code-to-pr",
		}); err != nil {
			return err
		}
		return rollbackMarker
	})
	if !errors.Is(err, rollbackMarker) {
		t.Fatalf("expected rollbackMarker, got %v", err)
	}
	if _, err := database.Queries().GetExecutionByID(ctx, rolledBackExecID); err == nil {
		t.Fatal("expected rolled back execution to not exist")
	}

	// Commit task + execution + River job atomically via WithPgxTx.
	var taskID, execID uuid.UUID
	var insertedJobID int64
	err = database.WithPgxTx(ctx, func(tx pgx.Tx, q gen.Querier) error {
		task, err := q.CreateTask(ctx, gen.CreateTaskParams{
			UserID:         user.ID,
			Title:          "Add healthcheck test",
			Prompt:         "Add unit test for health endpoint",
			RepoFullName:   "zeshhq/live-test",
			Status:         workflow.StatusPending,
			GithubIssueUrl: pgtype.Text{String: "https://github.com/zeshhq/live-test/issues/12", Valid: true},
		})
		if err != nil {
			return err
		}
		taskID = task.ID

		exec, err := q.CreateExecution(ctx, gen.CreateExecutionParams{
			TaskID:     task.ID,
			WorkflowID: "code-to-pr",
			Status:     workflow.StatusPending,
		})
		if err != nil {
			return err
		}
		execID = exec.ID

		res, err := client.InsertTaskTx(ctx, tx, ExecuteTaskArgs{
			TaskID:      task.ID,
			ExecutionID: exec.ID,
			WorkflowID:  "code-to-pr",
		})
		if err != nil {
			return err
		}
		insertedJobID = res.Job.ID
		return nil
	})
	if err != nil {
		t.Fatalf("transactional enqueue failed: %v", err)
	}

	waitForJob(t, completedCh, insertedJobID, 15*time.Second)

	execRow, err := database.Queries().GetExecutionByID(ctx, execID)
	if err != nil {
		t.Fatalf("GetExecutionByID failed: %v", err)
	}
	if execRow.Status != workflow.StatusCompleted {
		t.Fatalf("expected execution completed, got %s (err=%q)", execRow.Status, execRow.ErrorMessage.String)
	}
	if execRow.PrUrl.String != "https://github.com/zeshhq/live-test/pull/12" {
		t.Fatalf("unexpected pr_url: %q", execRow.PrUrl.String)
	}

	taskRow, err := database.Queries().GetTaskByID(ctx, taskID)
	if err != nil {
		t.Fatalf("GetTaskByID failed: %v", err)
	}
	if taskRow.Status != workflow.StatusCompleted {
		t.Fatalf("expected task completed, got %s", taskRow.Status)
	}

	steps, err := database.Queries().ListStepsByExecution(ctx, execID)
	if err != nil {
		t.Fatalf("ListStepsByExecution failed: %v", err)
	}
	if len(steps) != 6 {
		t.Fatalf("expected 6 checkpointed steps, got %d", len(steps))
	}
	for _, s := range steps {
		if s.Status != workflow.StatusCompleted {
			t.Fatalf("expected step %s completed, got %s", s.StepID, s.Status)
		}
		if strings.Contains(string(s.Output), "live-test-token") {
			t.Fatalf("step %s leaked secret token", s.StepID)
		}
	}

	sbs := sandboxes.Sandboxes()
	if len(sbs) != 1 || !sbs[0].IsStopped() {
		t.Fatalf("expected 1 stopped sandbox, got %d", len(sbs))
	}
}

func TestLiveQueue_FailureAndStopAndCancelIntegration(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://zesh:zesh_dev@localhost:5432/zesh?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	database, err := db.New(ctx, config.DatabaseConfig{
		URL:             dbURL,
		MaxConns:        5,
		MinConns:        1,
		MaxConnIdleTime: time.Minute,
	})
	if err != nil {
		t.Skipf("skipping live River + Postgres test (postgres unavailable at %s): %v", dbURL, err)
		return
	}
	defer database.Close()

	cfg := config.DefaultConfig()
	cfg.Queue.MaxWorkers = 1
	cfg.Queue.SoftStopTimeout = 2 * time.Second

	sandboxes := &liveTestSandboxManager{}
	vcsProvider := &vcs.MockProvider{
		GetCloneAuthFunc: func(_ context.Context, repo string) (vcs.CloneAuth, error) {
			return vcs.CloneAuth{
				CloneURL: "https://github.com/" + repo + ".git",
				Username: "x-access-token",
				Token:    "live-test-token",
			}, nil
		},
	}

	agentStarted := make(chan struct{}, 1)
	pipeline := workflow.NewPipeline(
		database.Queries(),
		sandboxes,
		vcsProvider,
		workflow.AgentFactoryFunc(func(context.Context) (workflow.AgentRunner, error) {
			return blockingAgentRunner{onStart: func(runCtx context.Context) *agent.RunResult {
				select {
				case agentStarted <- struct{}{}:
				default:
				}
				<-runCtx.Done()
				return &agent.RunResult{
					Status: agent.RunStatusFailed,
					Error:  runCtx.Err().Error(),
				}
			}}, nil
		}),
		mustLocalArtifactStore(t),
		cfg.Sandbox,
		cfg.Agent,
		cfg.Workflow,
	)

	client, err := New(ctx, cfg.Queue, database.Pool(), pipeline, WithTestOnly(true))
	if err != nil {
		t.Fatalf("queue.New failed: %v", err)
	}

	if err := client.Start(ctx); err != nil {
		t.Fatalf("client.Start failed: %v", err)
	}

	user, err := database.Queries().CreateUser(ctx, gen.CreateUserParams{
		GithubID:    "gh-m5-cancel-" + uuid.NewString(),
		GithubLogin: "m5-cancel-tester",
		Role:        "owner",
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	var taskID, execID uuid.UUID
	err = database.WithPgxTx(ctx, func(tx pgx.Tx, q gen.Querier) error {
		task, err := q.CreateTask(ctx, gen.CreateTaskParams{
			UserID:       user.ID,
			Title:        "Long running task",
			Prompt:       "Run until cancelled",
			RepoFullName: "zeshhq/live-test",
			Status:       workflow.StatusPending,
		})
		if err != nil {
			return err
		}
		taskID = task.ID

		exec, err := q.CreateExecution(ctx, gen.CreateExecutionParams{
			TaskID:     task.ID,
			WorkflowID: "code-to-pr",
			Status:     workflow.StatusPending,
		})
		if err != nil {
			return err
		}
		execID = exec.ID

		_, err = client.InsertTaskTx(ctx, tx, ExecuteTaskArgs{
			TaskID:      task.ID,
			ExecutionID: exec.ID,
			WorkflowID:  "code-to-pr",
		})
		return err
	})
	if err != nil {
		t.Fatalf("enqueue failed: %v", err)
	}

	select {
	case <-agentStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for worker to reach run_agent stage")
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	if err := client.StopAndCancel(stopCtx); err != nil {
		t.Fatalf("StopAndCancel failed: %v", err)
	}

	execRow, err := database.Queries().GetExecutionByID(ctx, execID)
	if err != nil {
		t.Fatalf("GetExecutionByID failed: %v", err)
	}
	if execRow.Status != workflow.StatusCancelled && execRow.Status != workflow.StatusFailed {
		t.Fatalf("expected cancelled/failed execution status, got %s", execRow.Status)
	}
	if !execRow.ErrorMessage.Valid || execRow.ErrorMessage.String == "" {
		t.Fatal("expected diagnostic error_message on interrupted execution")
	}

	taskRow, err := database.Queries().GetTaskByID(ctx, taskID)
	if err != nil {
		t.Fatalf("GetTaskByID failed: %v", err)
	}
	if taskRow.Status != execRow.Status {
		t.Fatalf("expected task status %s to match execution status, got %s", execRow.Status, taskRow.Status)
	}

	steps, err := database.Queries().ListStepsByExecution(ctx, execID)
	if err != nil {
		t.Fatalf("ListStepsByExecution failed: %v", err)
	}
	var cleanupStep gen.ExecutionStep
	for _, s := range steps {
		if s.StepID == workflow.StepCleanup {
			cleanupStep = s
		}
	}
	if cleanupStep.Status != workflow.StatusCompleted {
		t.Fatalf("expected cleanup step completed after StopAndCancel, got %s", cleanupStep.Status)
	}

	sbs := sandboxes.Sandboxes()
	if len(sbs) != 1 || !sbs[0].IsStopped() {
		t.Fatalf("expected 1 stopped sandbox after StopAndCancel, got %d", len(sbs))
	}
}

type blockingAgentRunner struct {
	onStart func(ctx context.Context) *agent.RunResult
}

func (r blockingAgentRunner) Run(ctx context.Context, _ agent.RunRequest) *agent.RunResult {
	return r.onStart(ctx)
}

func waitForJob(t *testing.T, ch <-chan *river.Event, jobID int64, timeout time.Duration) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case ev := <-ch:
			if ev != nil && ev.Job != nil && ev.Job.ID == jobID {
				return
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for job %d to complete", jobID)
		}
	}
}

type runnerFunc func(ctx context.Context, executionID uuid.UUID) error

func (f runnerFunc) Execute(ctx context.Context, executionID uuid.UUID) error {
	return f(ctx, executionID)
}

type liveTestSandboxManager struct {
	mu        sync.Mutex
	sandboxes []*sandbox.MockSandbox
}

func (m *liveTestSandboxManager) Create(_ context.Context, _ sandbox.CreateOpts) (sandbox.Sandbox, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sb := sandbox.NewMockSandbox("live-test-box")
	sb.SetOnExec(func(_ context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		switch strings.Join(cmd, " ") {
		case "git status --porcelain":
			return &sandbox.ExecResult{ExitCode: 0, Stdout: "M health.go\n"}, nil
		case "git remote get-url origin":
			return &sandbox.ExecResult{ExitCode: 0, Stdout: "https://github.com/zeshhq/live-test.git\n"}, nil
		default:
			return &sandbox.ExecResult{ExitCode: 0}, nil
		}
	})
	m.sandboxes = append(m.sandboxes, sb)
	return sb, nil
}

func (m *liveTestSandboxManager) Close() error { return nil }

func (m *liveTestSandboxManager) Sandboxes() []*sandbox.MockSandbox {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*sandbox.MockSandbox, len(m.sandboxes))
	copy(out, m.sandboxes)
	return out
}

func mustLocalArtifactStore(t *testing.T) artifact.Store {
	t.Helper()
	store, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	return store
}
