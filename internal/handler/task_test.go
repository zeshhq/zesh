package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river/rivertype"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/workflow"
)

type mockTransactor struct {
	queries gen.Querier
	err     error
}

func (m *mockTransactor) WithPgxTx(_ context.Context, fn func(tx pgx.Tx, q gen.Querier) error) error {
	if m.err != nil {
		return m.err
	}
	return fn(nil, m.queries)
}

func testUser(role string) gen.User {
	return gen.User{
		ID:          uuid.New(),
		GithubID:    "gh-1",
		GithubLogin: "alice",
		Role:        role,
		CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}
}

func TestTaskHandler_Create_AtomicTxAndEnqueue(t *testing.T) {
	user := testUser(auth.RoleMember)
	var enqueuedArgs queue.ExecuteTaskArgs

	queries := &db.MockQuerier{
		CreateTaskFunc: func(_ context.Context, arg gen.CreateTaskParams) (gen.Task, error) {
			return gen.Task{
				ID:           uuid.New(),
				UserID:       arg.UserID,
				Title:        arg.Title,
				Prompt:       arg.Prompt,
				RepoFullName: arg.RepoFullName,
				Status:       arg.Status,
				CreatedAt:    pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:    pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}, nil
		},
		CreateExecutionFunc: func(_ context.Context, arg gen.CreateExecutionParams) (gen.Execution, error) {
			return gen.Execution{
				ID:         uuid.New(),
				TaskID:     arg.TaskID,
				WorkflowID: arg.WorkflowID,
				Status:     arg.Status,
				CreatedAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
				UpdatedAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}, nil
		},
	}

	enqueuer := &queue.MockEnqueuer{
		InsertTaskTxFunc: func(_ context.Context, _ pgx.Tx, args queue.ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
			enqueuedArgs = args
			return &rivertype.JobInsertResult{}, nil
		},
	}

	h := NewTaskHandler(queries, &mockTransactor{queries: queries}, enqueuer)

	body, _ := json.Marshal(map[string]string{
		"title":          "Add rate limiting",
		"prompt":         "Protect /login with token bucket",
		"repo_full_name": "zeshhq/demo",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(body))
	req = req.WithContext(auth.WithUser(req.Context(), user))

	rr := httptest.NewRecorder()
	h.Create(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["task_id"] != enqueuedArgs.TaskID.String() {
		t.Fatalf("expected task_id %s, got %v", enqueuedArgs.TaskID, resp["task_id"])
	}
	if resp["execution_id"] != enqueuedArgs.ExecutionID.String() {
		t.Fatalf("expected execution_id %s, got %v", enqueuedArgs.ExecutionID, resp["execution_id"])
	}
	if enqueuedArgs.WorkflowID != defaultWorkflowID {
		t.Fatalf("expected default workflow %q, got %q", defaultWorkflowID, enqueuedArgs.WorkflowID)
	}
}

func TestTaskHandler_Create_ValidationErrors(t *testing.T) {
	user := testUser(auth.RoleMember)
	queries := &db.MockQuerier{}
	h := NewTaskHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{})

	cases := []struct {
		name string
		body map[string]string
	}{
		{"missing title", map[string]string{"prompt": "do it", "repo_full_name": "a/b"}},
		{"missing prompt", map[string]string{"title": "fix", "repo_full_name": "a/b"}},
		{"bad repo", map[string]string{"title": "fix", "prompt": "do it", "repo_full_name": "not-owner-repo"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(raw))
			req = req.WithContext(auth.WithUser(req.Context(), user))
			rr := httptest.NewRecorder()
			h.Create(rr, req)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", rr.Code)
			}
		})
	}
}

func TestTaskHandler_Delete_OwnershipAndRunningChecks(t *testing.T) {
	owner := testUser(auth.RoleMember)
	other := testUser(auth.RoleMember)
	taskID := uuid.New()

	queries := &db.MockQuerier{
		GetTaskByIDFunc: func(_ context.Context, id uuid.UUID) (gen.Task, error) {
			if id != taskID {
				return gen.Task{}, pgx.ErrNoRows
			}
			return gen.Task{ID: taskID, UserID: owner.ID}, nil
		},
		ListExecutionsByTaskFunc: func(context.Context, uuid.UUID) ([]gen.Execution, error) {
			return []gen.Execution{{ID: uuid.New(), Status: workflow.StatusRunning}}, nil
		},
	}

	h := NewTaskHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{})

	// Different member cannot delete.
	reqOther := httptest.NewRequest(http.MethodDelete, "/api/v1/tasks/"+taskID.String(), nil)
	reqOther.SetPathValue("id", taskID.String())
	reqOther = reqOther.WithContext(auth.WithUser(reqOther.Context(), other))
	rrOther := httptest.NewRecorder()
	h.Delete(rrOther, reqOther)
	if rrOther.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got %d", rrOther.Code)
	}

	// Running execution blocks delete with 409.
	reqOwner := httptest.NewRequest(http.MethodDelete, "/api/v1/tasks/"+taskID.String(), nil)
	reqOwner.SetPathValue("id", taskID.String())
	reqOwner = reqOwner.WithContext(auth.WithUser(reqOwner.Context(), owner))
	rrOwner := httptest.NewRecorder()
	h.Delete(rrOwner, reqOwner)
	if rrOwner.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d", rrOwner.Code)
	}
}

func TestTaskHandler_Get_NotFound(t *testing.T) {
	queries := &db.MockQuerier{
		GetTaskByIDFunc: func(context.Context, uuid.UUID) (gen.Task, error) {
			return gen.Task{}, errors.Join(pgx.ErrNoRows)
		},
	}
	h := NewTaskHandler(queries, &mockTransactor{queries: queries}, &queue.MockEnqueuer{})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+uuid.NewString(), nil)
	req.SetPathValue("id", uuid.NewString())
	rr := httptest.NewRecorder()
	h.Get(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", rr.Code)
	}
}
