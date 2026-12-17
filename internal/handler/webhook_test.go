package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river/rivertype"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/queue"
)

func signWebhookPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookHandler_SignatureAndConfigGuards(t *testing.T) {
	q := &db.MockQuerier{}
	tx := &mockTransactor{queries: q}
	enq := &queue.MockEnqueuer{}

	t.Run("unconfigured secret returns 503", func(t *testing.T) {
		h := NewWebhookHandler(config.WebhookConfig{}, q, tx, enq)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader([]byte(`{}`)))
		rec := httptest.NewRecorder()
		h.HandleGitHub(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})

	t.Run("invalid signature returns 401", func(t *testing.T) {
		h := NewWebhookHandler(config.WebhookConfig{GitHubSecret: "top-secret"}, q, tx, enq)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader([]byte(`{"zen":"keep it logically awesome"}`)))
		req.Header.Set("X-GitHub-Event", "ping")
		req.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
		rec := httptest.NewRecorder()
		h.HandleGitHub(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("valid ping returns 200 pong", func(t *testing.T) {
		secret := "top-secret"
		body := []byte(`{"zen":"keep it logically awesome"}`)
		h := NewWebhookHandler(config.WebhookConfig{GitHubSecret: secret}, q, tx, enq)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(body))
		req.Header.Set("X-GitHub-Event", "ping")
		req.Header.Set("X-Hub-Signature-256", signWebhookPayload(secret, body))
		rec := httptest.NewRecorder()
		h.HandleGitHub(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
}

func TestWebhookHandler_IssuesAssignedAndMentionComment(t *testing.T) {
	secret := "webhook-secret-123"
	actorID := uuid.New()

	var createdTasks []gen.CreateTaskParams
	var enqueued []queue.ExecuteTaskArgs

	q := &db.MockQuerier{
		GetUserByGithubIDFunc: func(_ context.Context, ghID string) (gen.User, error) {
			if ghID == "1001" {
				return gen.User{ID: actorID, GithubID: "1001", GithubLogin: "alice", Role: "member"}, nil
			}
			return gen.User{}, pgx.ErrNoRows
		},
		CreateTaskFunc: func(_ context.Context, arg gen.CreateTaskParams) (gen.Task, error) {
			createdTasks = append(createdTasks, arg)
			return gen.Task{
				ID:             uuid.New(),
				UserID:         arg.UserID,
				Title:          arg.Title,
				Prompt:         arg.Prompt,
				RepoFullName:   arg.RepoFullName,
				Status:         arg.Status,
				GithubIssueUrl: arg.GithubIssueUrl,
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

	tx := &mockTransactor{queries: q}
	enq := &queue.MockEnqueuer{
		InsertTaskTxFunc: func(_ context.Context, _ pgx.Tx, args queue.ExecuteTaskArgs) (*rivertype.JobInsertResult, error) {
			enqueued = append(enqueued, args)
			return &rivertype.JobInsertResult{}, nil
		},
	}

	h := NewWebhookHandler(config.WebhookConfig{
		GitHubSecret:    secret,
		TriggerLabel:    "zesh",
		TriggerMention:  "@zesh",
		TriggerAssignee: "zesh",
	}, q, tx, enq)

	t.Run("issue assigned to zesh triggers task", func(t *testing.T) {
		payload := map[string]any{
			"action": "assigned",
			"assignee": map[string]any{
				"id":    9999,
				"login": "zesh[bot]",
			},
			"repository": map[string]any{
				"full_name": "zeshhq/demo",
			},
			"issue": map[string]any{
				"number":   42,
				"title":    "Fix broken checkout button",
				"body":     "Checkout button does not respond on mobile.",
				"html_url": "https://github.com/zeshhq/demo/issues/42",
			},
			"sender": map[string]any{
				"id":    1001,
				"login": "alice",
				"type":  "User",
			},
		}
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(raw))
		req.Header.Set("X-GitHub-Event", "issues")
		req.Header.Set("X-Hub-Signature-256", signWebhookPayload(secret, raw))
		rec := httptest.NewRecorder()

		h.HandleGitHub(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202, body = %s", rec.Code, rec.Body.String())
		}
		if len(createdTasks) != 1 || len(enqueued) != 1 {
			t.Fatalf("expected 1 created task and 1 enqueued job, got %d / %d", len(createdTasks), len(enqueued))
		}
		if createdTasks[0].GithubIssueUrl.String != "https://github.com/zeshhq/demo/issues/42" {
			t.Fatalf("unexpected github_issue_url: %q", createdTasks[0].GithubIssueUrl.String)
		}
		if createdTasks[0].UserID != actorID {
			t.Fatalf("expected task user_id %s, got %s", actorID, createdTasks[0].UserID)
		}
	})

	t.Run("issue_comment mentioning @zesh triggers task", func(t *testing.T) {
		payload := map[string]any{
			"action": "created",
			"repository": map[string]any{
				"full_name": "zeshhq/demo",
			},
			"issue": map[string]any{
				"number":   43,
				"title":    "Add dark mode toggle",
				"body":     "Users requested dark mode.",
				"html_url": "https://github.com/zeshhq/demo/issues/43",
			},
			"comment": map[string]any{
				"body":     "Hey @zesh please implement this with Playwright tests!",
				"html_url": "https://github.com/zeshhq/demo/issues/43#issuecomment-1",
			},
			"sender": map[string]any{
				"id":    1001,
				"login": "alice",
				"type":  "User",
			},
		}
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(raw))
		req.Header.Set("X-GitHub-Event", "issue_comment")
		req.Header.Set("X-Hub-Signature-256", signWebhookPayload(secret, raw))
		rec := httptest.NewRecorder()

		h.HandleGitHub(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202, body = %s", rec.Code, rec.Body.String())
		}
		if len(createdTasks) != 2 || len(enqueued) != 2 {
			t.Fatalf("expected 2 created tasks and 2 enqueued jobs, got %d / %d", len(createdTasks), len(enqueued))
		}
	})

	t.Run("bot comments are ignored to avoid loops", func(t *testing.T) {
		payload := map[string]any{
			"action": "created",
			"repository": map[string]any{
				"full_name": "zeshhq/demo",
			},
			"issue": map[string]any{
				"number":   43,
				"title":    "Add dark mode toggle",
				"html_url": "https://github.com/zeshhq/demo/issues/43",
			},
			"comment": map[string]any{
				"body": "@zesh status update",
			},
			"sender": map[string]any{
				"id":    2002,
				"login": "zesh[bot]",
				"type":  "Bot",
			},
		}
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(raw))
		req.Header.Set("X-GitHub-Event", "issue_comment")
		req.Header.Set("X-Hub-Signature-256", signWebhookPayload(secret, raw))
		rec := httptest.NewRecorder()

		h.HandleGitHub(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if len(createdTasks) != 2 {
			t.Fatalf("bot comment should not enqueue a task")
		}
	})
}

func TestContainsMention(t *testing.T) {
	if !containsMention("Please fix this @zesh!", "@zesh") {
		t.Fatal("expected mention to match")
	}
	if !containsMention("@ZESH take a look", "@zesh") {
		t.Fatal("expected case-insensitive mention to match")
	}
	if !containsMention("🚀@zesh🎉", "@zesh") {
		t.Fatal("expected mention surrounded by multi-byte punctuation/emoji to match")
	}
	if containsMention("café@zesh", "@zesh") {
		t.Fatal("expected mention preceded by non-ASCII letter not to match")
	}
	if containsMention("email user@zeshhq.com", "@zesh") {
		t.Fatal("expected partial handle in email not to match")
	}
}
