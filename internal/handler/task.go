package handler

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/workflow"
)

const defaultWorkflowID = "code-to-pr"

// TaskHandler serves REST endpoints for task creation, inspection, and deletion.
type TaskHandler struct {
	queries  gen.Querier
	tx       Transactor
	enqueuer queue.Enqueuer
}

// NewTaskHandler constructs a TaskHandler with all mandatory persistence and queue dependencies.
func NewTaskHandler(queries gen.Querier, tx Transactor, enqueuer queue.Enqueuer) *TaskHandler {
	if queries == nil {
		panic("handler: queries cannot be nil")
	}
	if tx == nil {
		panic("handler: transactor cannot be nil")
	}
	if enqueuer == nil {
		panic("handler: queue enqueuer cannot be nil")
	}
	return &TaskHandler{
		queries:  queries,
		tx:       tx,
		enqueuer: enqueuer,
	}
}

type createTaskRequest struct {
	Title          string `json:"title"`
	Prompt         string `json:"prompt"`
	RepoFullName   string `json:"repo_full_name"`
	WorkflowID     string `json:"workflow_id"`
	GithubIssueURL string `json:"github_issue_url"`
}

// Create atomically creates a task, its initial execution record, and the River job
// within a single PostgreSQL transaction.
func (h *TaskHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	title := strings.TrimSpace(req.Title)
	prompt := strings.TrimSpace(req.Prompt)
	repo := strings.TrimSpace(req.RepoFullName)
	workflowID := strings.TrimSpace(req.WorkflowID)
	if workflowID == "" {
		workflowID = defaultWorkflowID
	}

	if title == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "title is required")
		return
	}
	if prompt == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "prompt is required")
		return
	}
	if !isValidRepoFullName(repo) {
		writeError(w, http.StatusBadRequest, "validation_error", "repo_full_name must be in owner/repo format")
		return
	}

	var issueURL pgtype.Text
	if trimmed := strings.TrimSpace(req.GithubIssueURL); trimmed != "" {
		issueURL = pgtype.Text{String: trimmed, Valid: true}
	}

	var (
		createdTask gen.Task
		createdExec gen.Execution
	)

	err := h.tx.WithPgxTx(r.Context(), func(tx pgx.Tx, q gen.Querier) error {
		var err error
		createdTask, err = q.CreateTask(r.Context(), gen.CreateTaskParams{
			UserID:         user.ID,
			Title:          title,
			Prompt:         prompt,
			RepoFullName:   repo,
			Status:         workflow.StatusPending,
			GithubIssueUrl: issueURL,
		})
		if err != nil {
			return err
		}

		createdExec, err = q.CreateExecution(r.Context(), gen.CreateExecutionParams{
			TaskID:     createdTask.ID,
			WorkflowID: workflowID,
			Status:     workflow.StatusPending,
		})
		if err != nil {
			return err
		}

		_, err = h.enqueuer.InsertTaskTx(r.Context(), tx, queue.ExecuteTaskArgs{
			TaskID:      createdTask.ID,
			ExecutionID: createdExec.ID,
			WorkflowID:  workflowID,
		})
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "task_create_failed", "failed to create and enqueue task")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"task_id":      createdTask.ID,
		"execution_id": createdExec.ID,
		"task":         toTaskDTO(createdTask),
		"execution":    toExecutionDTO(createdExec),
	})
}

// List returns paginated tasks, optionally filtered to the caller when ?mine=true.
func (h *TaskHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)

	var (
		tasks []gen.Task
		err   error
	)
	if r.URL.Query().Get("mine") == "true" {
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		tasks, err = h.queries.ListTasksByUser(r.Context(), gen.ListTasksByUserParams{
			UserID: user.ID,
			Limit:  limit,
			Offset: offset,
		})
	} else {
		tasks, err = h.queries.ListTasks(r.Context(), gen.ListTasksParams{
			Limit:  limit,
			Offset: offset,
		})
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_tasks_failed", "failed to list tasks")
		return
	}

	dtos := make([]taskDTO, 0, len(tasks))
	for _, t := range tasks {
		dtos = append(dtos, toTaskDTO(t))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"tasks":  dtos,
		"limit":  limit,
		"offset": offset,
	})
}

// Get returns a task and its execution history.
func (h *TaskHandler) Get(w http.ResponseWriter, r *http.Request) {
	taskID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid task id")
		return
	}

	task, err := h.queries.GetTaskByID(r.Context(), taskID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "task not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_task_failed", "failed to fetch task")
		return
	}

	execs, err := h.queries.ListExecutionsByTask(r.Context(), task.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_executions_failed", "failed to fetch task executions")
		return
	}

	execDTOs := make([]executionDTO, 0, len(execs))
	for _, e := range execs {
		execDTOs = append(execDTOs, toExecutionDTO(e))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"task":       toTaskDTO(task),
		"executions": execDTOs,
	})
}

// Delete removes a task when initiated by its creator or an admin/owner, provided
// no execution is currently running.
func (h *TaskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	taskID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid task id")
		return
	}

	task, err := h.queries.GetTaskByID(r.Context(), taskID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "task not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_task_failed", "failed to fetch task")
		return
	}

	if task.UserID != user.ID && !auth.HasRole(user.Role, auth.RoleAdmin) {
		writeError(w, http.StatusForbidden, "forbidden", "only the task creator or an admin can delete this task")
		return
	}

	execs, err := h.queries.ListExecutionsByTask(r.Context(), task.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_executions_failed", "failed to verify task executions")
		return
	}
	for _, e := range execs {
		if e.Status == workflow.StatusRunning {
			writeError(w, http.StatusConflict, "task_running", "cancel the active execution before deleting this task")
			return
		}
	}

	if err := h.queries.DeleteTask(r.Context(), task.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "delete_task_failed", "failed to delete task")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func isValidRepoFullName(repo string) bool {
	if strings.ContainsAny(repo, " \t\n\r") {
		return false
	}
	parts := strings.Split(repo, "/")
	return len(parts) == 2 && parts[0] != "" && parts[1] != ""
}
