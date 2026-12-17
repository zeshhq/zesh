package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/sse"
	"github.com/zeshhq/zesh/internal/workflow"
)

type mockCanceler struct {
	cancelFn func(uuid.UUID) bool
}

func (m *mockCanceler) Cancel(id uuid.UUID) bool {
	if m.cancelFn != nil {
		return m.cancelFn(id)
	}
	return false
}

type pipeResponseWriter struct {
	header     http.Header
	statusOnce sync.Once
	statusCode int
	pw         *io.PipeWriter
}

func newPipeResponseWriter() (*pipeResponseWriter, *io.PipeReader) {
	pr, pw := io.Pipe()
	return &pipeResponseWriter{
		header: make(http.Header),
		pw:     pw,
	}, pr
}

func (w *pipeResponseWriter) Header() http.Header { return w.header }
func (w *pipeResponseWriter) WriteHeader(code int) {
	w.statusOnce.Do(func() { w.statusCode = code })
}
func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(p)
}
func (w *pipeResponseWriter) Flush() {}
func (w *pipeResponseWriter) Close() { _ = w.pw.Close() }

func TestExecutionHandler_StreamEvents_LiveAndTerminal(t *testing.T) {
	execID := uuid.New()
	taskID := uuid.New()
	broker := sse.NewBroker()
	defer broker.Close()

	queries := &db.MockQuerier{
		GetExecutionByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Execution, error) {
			if id != execID {
				return gen.Execution{}, pgx.ErrNoRows
			}
			return gen.Execution{
				ID:         execID,
				TaskID:     taskID,
				WorkflowID: "code-to-pr",
				Status:     workflow.StatusRunning,
				CreatedAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}, nil
		},
		ListStepsByExecutionFunc: func(context.Context, uuid.UUID) ([]gen.ExecutionStep, error) {
			return []gen.ExecutionStep{
				{
					ID:          uuid.New(),
					ExecutionID: execID,
					StepOrder:   1,
					StepID:      workflow.StepCreateBox,
					Status:      workflow.StatusCompleted,
				},
			}, nil
		},
	}

	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}
	h := NewExecutionHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{}, broker, &mockCanceler{}, artStore)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/executions/{id}/events", h.StreamEvents)

	pw, pr := newPipeResponseWriter()
	defer func() { _ = pr.Close() }()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID.String()+"/events", nil)
	handlerDone := make(chan struct{})
	go func() {
		defer close(handlerDone)
		defer pw.Close()
		mux.ServeHTTP(pw, req)
	}()

	// Wait until subscriber is registered before publishing live events.
	deadline := time.Now().Add(time.Second)
	for broker.SubscriberCount(execID) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if broker.SubscriberCount(execID) != 1 {
		t.Fatalf("expected 1 active SSE subscriber, got %d", broker.SubscriberCount(execID))
	}

	broker.Publish(sse.Event{
		ExecutionID: execID,
		Type:        "agent.thought",
		StepID:      workflow.StepRunAgent,
		Data:        map[string]string{"thought": "Checking tests"},
	})
	broker.Publish(sse.Event{
		ExecutionID: execID,
		Type:        "execution.completed",
		Status:      workflow.StatusCompleted,
	})

	scanner := bufio.NewScanner(pr)
	var events []string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			events = append(events, strings.TrimPrefix(line, "event: "))
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan SSE stream: %v", err)
	}
	<-handlerDone

	if pw.statusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", pw.statusCode)
	}
	if ct := pw.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream content type, got %q", ct)
	}

	want := []string{"execution.snapshot", "agent.thought", "execution.completed"}
	if len(events) != len(want) {
		t.Fatalf("expected SSE events %v, got %v", want, events)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Errorf("event[%d] = %q, want %q", i, events[i], want[i])
		}
	}
}

func TestExecutionHandler_Cancel_RunningAndPending(t *testing.T) {
	user := testUser(auth.RoleMember)
	execID := uuid.New()
	taskID := uuid.New()
	broker := sse.NewBroker()
	defer broker.Close()

	queries := &db.MockQuerier{
		GetExecutionByIDFunc: func(context.Context, uuid.UUID) (gen.Execution, error) {
			return gen.Execution{ID: execID, TaskID: taskID, Status: workflow.StatusRunning}, nil
		},
		GetTaskByIDFunc: func(context.Context, uuid.UUID) (gen.Task, error) {
			return gen.Task{ID: taskID, UserID: user.ID}, nil
		},
		CancelExecutionFunc: func(context.Context, gen.CancelExecutionParams) (gen.Execution, error) {
			return gen.Execution{ID: execID, TaskID: taskID, Status: workflow.StatusCancelled}, nil
		},
	}

	// Active in-process execution returns 202 Accepted.
	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}
	hActive := NewExecutionHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{}, broker, &mockCanceler{
		cancelFn: func(id uuid.UUID) bool { return id == execID },
	}, artStore)
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID.String()+"/cancel", nil)
	req1.SetPathValue("id", execID.String())
	req1 = req1.WithContext(auth.WithUser(req1.Context(), user))
	rr1 := httptest.NewRecorder()
	hActive.Cancel(rr1, req1)
	if rr1.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for active execution, got %d", rr1.Code)
	}

	// Queued pending execution returns 200 OK and emits execution.cancelled.
	ch, unsub := broker.Subscribe(execID)
	defer unsub()

	queries.GetExecutionByIDFunc = func(context.Context, uuid.UUID) (gen.Execution, error) {
		return gen.Execution{ID: execID, TaskID: taskID, Status: workflow.StatusPending}, nil
	}
	hQueued := NewExecutionHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{}, broker, &mockCanceler{}, artStore)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID.String()+"/cancel", nil)
	req2.SetPathValue("id", execID.String())
	req2 = req2.WithContext(auth.WithUser(req2.Context(), user))
	rr2 := httptest.NewRecorder()
	hQueued.Cancel(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for queued execution, got %d: %s", rr2.Code, rr2.Body.String())
	}

	select {
	case ev := <-ch:
		if ev.Type != "execution.cancelled" {
			t.Fatalf("expected execution.cancelled event, got %s", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("expected execution.cancelled SSE event")
	}
}

func TestExecutionHandler_Retry(t *testing.T) {
	execID := uuid.New()
	taskID := uuid.New()
	broker := sse.NewBroker()
	defer broker.Close()

	queries := &db.MockQuerier{
		GetExecutionByIDFunc: func(context.Context, uuid.UUID) (gen.Execution, error) {
			return gen.Execution{ID: execID, TaskID: taskID, WorkflowID: "code-to-pr", Status: workflow.StatusFailed}, nil
		},
		CreateExecutionFunc: func(_ context.Context, arg gen.CreateExecutionParams) (gen.Execution, error) {
			return gen.Execution{ID: uuid.New(), TaskID: arg.TaskID, WorkflowID: arg.WorkflowID, Status: arg.Status}, nil
		},
	}

	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}
	h := NewExecutionHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{}, broker, &mockCanceler{}, artStore)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID.String()+"/retry", nil)
	req.SetPathValue("id", execID.String())
	rr := httptest.NewRecorder()
	h.Retry(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created on retry, got %d: %s", rr.Code, rr.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode retry response: %v", err)
	}
	if body["execution_id"] == "" {
		t.Fatal("expected new execution_id in retry response")
	}
}

func TestExecutionHandler_GetArtifact(t *testing.T) {
	artStore, err := artifact.NewLocalStore(config.StorageConfig{ArtifactsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewLocalStore() error = %v", err)
	}
	payload := []byte("\x89PNG\r\n\x1a\nfake-image")
	relPath, err := artStore.Save(context.Background(), "exec-42", "screenshot.png", payload)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	artID := uuid.New()
	queries := &db.MockQuerier{
		GetArtifactByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Artifact, error) {
			if id != artID {
				return gen.Artifact{}, pgx.ErrNoRows
			}
			return gen.Artifact{
				ID:       artID,
				Name:     "screenshot.png",
				Path:     relPath,
				MimeType: pgtype.Text{String: "image/png", Valid: true},
			}, nil
		},
	}

	broker := sse.NewBroker()
	defer broker.Close()
	h := NewExecutionHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{}, broker, &mockCanceler{}, artStore)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/"+artID.String(), nil)
	req.SetPathValue("id", artID.String())
	rr := httptest.NewRecorder()
	h.GetArtifact(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if csp := rr.Header().Get("Content-Security-Policy"); csp != "sandbox" {
		t.Fatalf("Content-Security-Policy = %q, want sandbox", csp)
	}
	if cd := rr.Header().Get("Content-Disposition"); cd != "inline; filename=screenshot.png" {
		t.Fatalf("Content-Disposition = %q, want inline; filename=screenshot.png", cd)
	}
	if rr.Body.String() != string(payload) {
		t.Fatalf("body mismatch")
	}
}
