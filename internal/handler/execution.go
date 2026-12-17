package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/sse"
	"github.com/zeshhq/zesh/internal/workflow"
)

const sseKeepaliveInterval = 15 * time.Second

// ExecutionHandler serves REST and real-time SSE streaming endpoints for executions.
type ExecutionHandler struct {
	queries   gen.Querier
	tx        Transactor
	enqueuer  queue.Enqueuer
	broker    *sse.Broker
	canceler  ExecutionCanceler
	artifacts artifact.Store
}

// NewExecutionHandler constructs an ExecutionHandler with all mandatory dependencies.
func NewExecutionHandler(
	queries gen.Querier,
	tx Transactor,
	enqueuer queue.Enqueuer,
	broker *sse.Broker,
	canceler ExecutionCanceler,
	artifacts artifact.Store,
) *ExecutionHandler {
	if queries == nil {
		panic("handler: queries cannot be nil")
	}
	if tx == nil {
		panic("handler: transactor cannot be nil")
	}
	if enqueuer == nil {
		panic("handler: queue enqueuer cannot be nil")
	}
	if broker == nil {
		panic("handler: sse broker cannot be nil")
	}
	if canceler == nil {
		panic("handler: execution canceler cannot be nil")
	}
	if artifacts == nil {
		panic("handler: artifact store cannot be nil")
	}
	return &ExecutionHandler{
		queries:   queries,
		tx:        tx,
		enqueuer:  enqueuer,
		broker:    broker,
		canceler:  canceler,
		artifacts: artifacts,
	}
}

// List returns paginated execution records ordered by most recent first.
func (h *ExecutionHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	execs, err := h.queries.ListExecutions(r.Context(), gen.ListExecutionsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_executions_failed", "failed to list executions")
		return
	}

	dtos := make([]executionDTO, 0, len(execs))
	taskCache := make(map[string]gen.Task, len(execs))
	for _, e := range execs {
		dto := toExecutionDTO(e)
		key := e.TaskID.String()
		t, ok := taskCache[key]
		if !ok {
			if fetched, err := h.queries.GetTaskByID(r.Context(), e.TaskID); err == nil {
				t = fetched
				taskCache[key] = fetched
				ok = true
			}
		}
		if ok {
			title := t.Title
			repo := t.RepoFullName
			dto.TaskTitle = &title
			dto.RepoFullName = &repo
		}
		dtos = append(dtos, dto)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"executions": dtos,
		"limit":      limit,
		"offset":     offset,
	})
}

// Get returns full execution details including parent task, ordered steps, and artifacts.
func (h *ExecutionHandler) Get(w http.ResponseWriter, r *http.Request) {
	execID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid execution id")
		return
	}

	exec, err := h.queries.GetExecutionByID(r.Context(), execID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "execution not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_execution_failed", "failed to fetch execution")
		return
	}

	task, err := h.queries.GetTaskByID(r.Context(), exec.TaskID)
	if err != nil && !isNotFound(err) {
		writeError(w, http.StatusInternalServerError, "get_task_failed", "failed to fetch parent task")
		return
	}

	steps, err := h.queries.ListStepsByExecution(r.Context(), exec.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_steps_failed", "failed to fetch execution steps")
		return
	}

	artifacts, err := h.queries.ListArtifactsByExecution(r.Context(), exec.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_artifacts_failed", "failed to fetch execution artifacts")
		return
	}

	stepDTOs := make([]executionStepDTO, 0, len(steps))
	for _, s := range steps {
		stepDTOs = append(stepDTOs, toExecutionStepDTO(s))
	}
	artifactDTOs := make([]artifactDTO, 0, len(artifacts))
	for _, a := range artifacts {
		artifactDTOs = append(artifactDTOs, toArtifactDTO(a))
	}

	resp := map[string]any{
		"execution": toExecutionDTO(exec),
		"steps":     stepDTOs,
		"artifacts": artifactDTOs,
	}
	if task.ID != exec.TaskID {
		resp["task"] = nil
	} else {
		resp["task"] = toTaskDTO(task)
	}

	writeJSON(w, http.StatusOK, resp)
}

// Cancel stops an active or pending execution. Running executions are interrupted
// via the in-process cancel registry so deferred sandbox cleanup runs immediately.
func (h *ExecutionHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	execID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid execution id")
		return
	}

	exec, err := h.queries.GetExecutionByID(r.Context(), execID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "execution not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_execution_failed", "failed to fetch execution")
		return
	}

	task, err := h.queries.GetTaskByID(r.Context(), exec.TaskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "get_task_failed", "failed to fetch parent task")
		return
	}
	if task.UserID != user.ID && !auth.HasRole(user.Role, auth.RoleAdmin) {
		writeError(w, http.StatusForbidden, "forbidden", "only the task creator or an admin can cancel this execution")
		return
	}

	if isTerminalStatus(exec.Status) {
		writeError(w, http.StatusConflict, "already_terminal", fmt.Sprintf("execution is already %s", exec.Status))
		return
	}

	if h.canceler.Cancel(exec.ID) {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status":       "cancelling",
			"execution_id": exec.ID,
		})
		return
	}

	cancelled, err := h.queries.CancelExecution(r.Context(), gen.CancelExecutionParams{
		ID:           exec.ID,
		ErrorMessage: pgtype.Text{Valid: false},
	})
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusConflict, "already_terminal", "execution can no longer be cancelled")
			return
		}
		writeError(w, http.StatusInternalServerError, "cancel_failed", "failed to cancel execution")
		return
	}

	_, _ = h.queries.UpdateTaskStatus(r.Context(), gen.UpdateTaskStatusParams{
		ID:     task.ID,
		Status: workflow.StatusCancelled,
	})

	h.broker.Publish(sse.Event{
		ExecutionID: exec.ID,
		Type:        "execution.cancelled",
		Status:      workflow.StatusCancelled,
		Data:        map[string]any{"reason": "cancelled by user"},
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"execution": toExecutionDTO(cancelled),
	})
}

// Retry creates and enqueues a new execution attempt for a terminal execution's task.
func (h *ExecutionHandler) Retry(w http.ResponseWriter, r *http.Request) {
	execID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid execution id")
		return
	}

	prev, err := h.queries.GetExecutionByID(r.Context(), execID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "execution not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_execution_failed", "failed to fetch execution")
		return
	}

	if !isTerminalStatus(prev.Status) {
		writeError(w, http.StatusConflict, "execution_active", "cannot retry an execution that is still active")
		return
	}

	var nextExec gen.Execution
	err = h.tx.WithPgxTx(r.Context(), func(tx pgx.Tx, q gen.Querier) error {
		var err error
		nextExec, err = q.CreateExecution(r.Context(), gen.CreateExecutionParams{
			TaskID:     prev.TaskID,
			WorkflowID: prev.WorkflowID,
			Status:     workflow.StatusPending,
		})
		if err != nil {
			return err
		}

		if _, err := q.UpdateTaskStatus(r.Context(), gen.UpdateTaskStatusParams{
			ID:     prev.TaskID,
			Status: workflow.StatusPending,
		}); err != nil {
			return err
		}

		_, err = h.enqueuer.InsertTaskTx(r.Context(), tx, queue.ExecuteTaskArgs{
			TaskID:      prev.TaskID,
			ExecutionID: nextExec.ID,
			WorkflowID:  prev.WorkflowID,
		})
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "retry_failed", "failed to enqueue execution retry")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"execution_id": nextExec.ID,
		"execution":    toExecutionDTO(nextExec),
	})
}

// StreamEvents streams real-time Server-Sent Events (SSE) for an execution until
// the execution completes, fails, is cancelled, or the client disconnects.
func (h *ExecutionHandler) StreamEvents(w http.ResponseWriter, r *http.Request) {
	execID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid execution id")
		return
	}

	exec, err := h.queries.GetExecutionByID(r.Context(), execID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "execution not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_execution_failed", "failed to fetch execution")
		return
	}

	steps, err := h.queries.ListStepsByExecution(r.Context(), exec.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_steps_failed", "failed to fetch execution steps")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "response writer does not support streaming")
		return
	}

	// Clear the server-level write timeout so long-lived SSE streams stay open.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	// Subscribe and capture buffered history before writing the initial snapshot so
	// events emitted right after reading from Postgres or prior to joining are not missed.
	eventsCh, unsubscribe := h.broker.Subscribe(exec.ID)
	defer unsubscribe()
	history := h.broker.History(exec.ID)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	stepDTOs := make([]executionStepDTO, 0, len(steps))
	for _, s := range steps {
		stepDTOs = append(stepDTOs, toExecutionStepDTO(s))
	}

	if err := writeSSEEvent(w, sse.Event{
		ExecutionID: exec.ID,
		Type:        "execution.snapshot",
		Status:      exec.Status,
		Timestamp:   time.Now().UTC(),
		Data: map[string]any{
			"execution": toExecutionDTO(exec),
			"steps":     stepDTOs,
		},
	}); err != nil {
		return
	}
	flusher.Flush()

	seenIDs := make(map[string]struct{}, len(history))
	for _, ev := range history {
		if !strings.HasPrefix(ev.Type, "agent.") {
			continue
		}
		if ev.ID != "" {
			seenIDs[ev.ID] = struct{}{}
		}
		if err := writeSSEEvent(w, ev); err != nil {
			return
		}
	}
	if len(seenIDs) > 0 {
		flusher.Flush()
	}

	if isTerminalStatus(exec.Status) {
		return
	}

	ticker := time.NewTicker(sseKeepaliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-eventsCh:
			if !open {
				return
			}
			if ev.ID != "" {
				if _, dup := seenIDs[ev.ID]; dup {
					continue
				}
				seenIDs[ev.ID] = struct{}{}
			}
			if err := writeSSEEvent(w, ev); err != nil {
				return
			}
			flusher.Flush()
			if isTerminalEvent(ev.Type) {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, ev sse.Event) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if ev.ID != "" {
		if _, err := fmt.Fprintf(w, "id: %s\n", ev.ID); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload)
	return err
}

func isTerminalStatus(status string) bool {
	return status == workflow.StatusCompleted || status == workflow.StatusFailed || status == workflow.StatusCancelled
}

func isTerminalEvent(eventType string) bool {
	return eventType == "execution.completed" || eventType == "execution.failed" || eventType == "execution.cancelled"
}

// GetArtifact streams the raw bytes of a persisted execution artifact.
func (h *ExecutionHandler) GetArtifact(w http.ResponseWriter, r *http.Request) {
	artifactID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid artifact id")
		return
	}

	rec, err := h.queries.GetArtifactByID(r.Context(), artifactID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "artifact not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_artifact_failed", "failed to fetch artifact metadata")
		return
	}

	data, err := h.artifacts.Get(r.Context(), rec.Path)
	if err != nil {
		if errors.Is(err, artifact.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "artifact content not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "read_artifact_failed", "failed to read artifact content")
		return
	}

	contentType := "application/octet-stream"
	if rec.MimeType.Valid && rec.MimeType.String != "" {
		contentType = rec.MimeType.String
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	if disposition := mime.FormatMediaType("inline", map[string]string{"filename": path.Base(rec.Name)}); disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
