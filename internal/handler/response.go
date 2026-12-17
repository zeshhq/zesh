package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/db/gen"
)

const maxRequestBodyBytes = 1 << 20 // 1 MiB

// Transactor executes multiple database operations and River job enqueues atomically.
type Transactor interface {
	WithPgxTx(ctx context.Context, fn func(tx pgx.Tx, q gen.Querier) error) error
}

// ExecutionCanceler interrupts an active in-process pipeline execution.
type ExecutionCanceler interface {
	Cancel(executionID uuid.UUID) bool
}

type taskDTO struct {
	ID             uuid.UUID `json:"id"`
	UserID         uuid.UUID `json:"user_id"`
	Title          string    `json:"title"`
	Prompt         string    `json:"prompt"`
	RepoFullName   string    `json:"repo_full_name"`
	Status         string    `json:"status"`
	GithubIssueURL *string   `json:"github_issue_url,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type executionDTO struct {
	ID            uuid.UUID       `json:"id"`
	TaskID        uuid.UUID       `json:"task_id"`
	TaskTitle     *string         `json:"task_title,omitempty"`
	RepoFullName  *string         `json:"repo_full_name,omitempty"`
	WorkflowID    string          `json:"workflow_id"`
	Status        string          `json:"status"`
	CurrentStep   *string         `json:"current_step,omitempty"`
	PRURL         *string         `json:"pr_url,omitempty"`
	SandboxID     *string         `json:"sandbox_id,omitempty"`
	ResultSummary json.RawMessage `json:"result_summary,omitempty"`
	ErrorMessage  *string         `json:"error_message,omitempty"`
	StartedAt     *time.Time      `json:"started_at,omitempty"`
	FinishedAt    *time.Time      `json:"finished_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

type executionStepDTO struct {
	ID           uuid.UUID       `json:"id"`
	ExecutionID  uuid.UUID       `json:"execution_id"`
	StepOrder    int32           `json:"step_order"`
	StepID       string          `json:"step_id"`
	Status       string          `json:"status"`
	Output       json.RawMessage `json:"output,omitempty"`
	ErrorMessage *string         `json:"error_message,omitempty"`
	StartedAt    *time.Time      `json:"started_at,omitempty"`
	FinishedAt   *time.Time      `json:"finished_at,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type artifactDTO struct {
	ID          uuid.UUID  `json:"id"`
	ExecutionID uuid.UUID  `json:"execution_id"`
	StepID      *uuid.UUID `json:"step_id,omitempty"`
	Type        string     `json:"type"`
	Name        string     `json:"name"`
	Path        string     `json:"path"`
	SizeBytes   int64      `json:"size_bytes"`
	MimeType    *string    `json:"mime_type,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

type userDTO struct {
	ID          uuid.UUID `json:"id"`
	GithubID    string    `json:"github_id"`
	GithubLogin string    `json:"github_login"`
	Email       *string   `json:"email,omitempty"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toTaskDTO(t gen.Task) taskDTO {
	return taskDTO{
		ID:             t.ID,
		UserID:         t.UserID,
		Title:          t.Title,
		Prompt:         t.Prompt,
		RepoFullName:   t.RepoFullName,
		Status:         t.Status,
		GithubIssueURL: nullableText(t.GithubIssueUrl),
		CreatedAt:      t.CreatedAt.Time,
		UpdatedAt:      t.UpdatedAt.Time,
	}
}

func toExecutionDTO(e gen.Execution) executionDTO {
	return executionDTO{
		ID:            e.ID,
		TaskID:        e.TaskID,
		WorkflowID:    e.WorkflowID,
		Status:        e.Status,
		CurrentStep:   nullableText(e.CurrentStep),
		PRURL:         nullableText(e.PrUrl),
		SandboxID:     nullableText(e.SandboxID),
		ResultSummary: rawJSON(e.ResultSummary),
		ErrorMessage:  nullableText(e.ErrorMessage),
		StartedAt:     nullableTime(e.StartedAt),
		FinishedAt:    nullableTime(e.FinishedAt),
		CreatedAt:     e.CreatedAt.Time,
		UpdatedAt:     e.UpdatedAt.Time,
	}
}

func toExecutionStepDTO(s gen.ExecutionStep) executionStepDTO {
	return executionStepDTO{
		ID:           s.ID,
		ExecutionID:  s.ExecutionID,
		StepOrder:    s.StepOrder,
		StepID:       s.StepID,
		Status:       s.Status,
		Output:       rawJSON(s.Output),
		ErrorMessage: nullableText(s.ErrorMessage),
		StartedAt:    nullableTime(s.StartedAt),
		FinishedAt:   nullableTime(s.FinishedAt),
		CreatedAt:    s.CreatedAt.Time,
		UpdatedAt:    s.UpdatedAt.Time,
	}
}

func toArtifactDTO(a gen.Artifact) artifactDTO {
	return artifactDTO{
		ID:          a.ID,
		ExecutionID: a.ExecutionID,
		StepID:      a.StepID,
		Type:        a.Type,
		Name:        a.Name,
		Path:        a.Path,
		SizeBytes:   a.SizeBytes,
		MimeType:    nullableText(a.MimeType),
		CreatedAt:   a.CreatedAt.Time,
	}
}

func toUserDTO(u gen.User) userDTO {
	return userDTO{
		ID:          u.ID,
		GithubID:    u.GithubID,
		GithubLogin: u.GithubLogin,
		Email:       nullableText(u.Email),
		Role:        u.Role,
		CreatedAt:   u.CreatedAt.Time,
		UpdatedAt:   u.UpdatedAt.Time,
	}
}

func nullableText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func nullableTime(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	v := ts.Time
	return &v
}

func rawJSON(data []byte) json.RawMessage {
	if len(data) == 0 {
		return nil
	}
	return json.RawMessage(data)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body cannot be empty")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body cannot be empty")
		}
		return err
	}
	return nil
}

func parseUUIDParam(r *http.Request, name string) (uuid.UUID, error) {
	return uuid.Parse(r.PathValue(name))
}

func parsePagination(r *http.Request) (limit, offset int32) {
	limit = 20
	offset = 0

	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			if parsed > 100 {
				parsed = 100
			}
			limit = int32(parsed)
		}
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			offset = int32(parsed)
		}
	}
	return limit, offset
}

func isNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows)
}
