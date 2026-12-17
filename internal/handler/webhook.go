package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/queue"
	"github.com/zeshhq/zesh/internal/workflow"
)

// WebhookHandler ingests signed GitHub webhook events and enqueues autonomous tasks.
type WebhookHandler struct {
	cfg      config.WebhookConfig
	queries  gen.Querier
	tx       Transactor
	enqueuer queue.Enqueuer
}

// NewWebhookHandler constructs a WebhookHandler with all mandatory dependencies.
func NewWebhookHandler(
	cfg config.WebhookConfig,
	queries gen.Querier,
	tx Transactor,
	enqueuer queue.Enqueuer,
) *WebhookHandler {
	if queries == nil {
		panic("handler: queries cannot be nil")
	}
	if tx == nil {
		panic("handler: transactor cannot be nil")
	}
	if enqueuer == nil {
		panic("handler: queue enqueuer cannot be nil")
	}
	return &WebhookHandler{
		cfg:      cfg,
		queries:  queries,
		tx:       tx,
		enqueuer: enqueuer,
	}
}

type webhookSender struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Type  string `json:"type"`
}

type webhookLabel struct {
	Name string `json:"name"`
}

type webhookRepo struct {
	FullName string `json:"full_name"`
}

type webhookIssue struct {
	Number  int            `json:"number"`
	Title   string         `json:"title"`
	Body    string         `json:"body"`
	HTMLURL string         `json:"html_url"`
	Labels  []webhookLabel `json:"labels"`
}

type webhookComment struct {
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
}

type githubIssuesPayload struct {
	Action     string         `json:"action"`
	Issue      webhookIssue   `json:"issue"`
	Label      *webhookLabel  `json:"label"`
	Assignee   *webhookSender `json:"assignee"`
	Repository webhookRepo    `json:"repository"`
	Sender     webhookSender  `json:"sender"`
}

type githubIssueCommentPayload struct {
	Action     string         `json:"action"`
	Issue      webhookIssue   `json:"issue"`
	Comment    webhookComment `json:"comment"`
	Repository webhookRepo    `json:"repository"`
	Sender     webhookSender  `json:"sender"`
}

type webhookTaskTrigger struct {
	Reason       string
	RepoFullName string
	Title        string
	Prompt       string
	IssueURL     string
	Sender       webhookSender
}

// HandleGitHub verifies the GitHub HMAC-SHA256 webhook signature and triggers tasks
// on qualifying issue assignments, labels, or mention comments.
func (h *WebhookHandler) HandleGitHub(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(h.cfg.GitHubSecret)
	if secret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook_not_configured", "github webhook secret is not configured")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "failed to read webhook payload")
		return
	}

	if !verifyGitHubSignature(secret, body, r.Header.Get("X-Hub-Signature-256")) {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "invalid webhook signature")
		return
	}

	eventType := strings.TrimSpace(r.Header.Get("X-GitHub-Event"))
	switch eventType {
	case "ping":
		writeJSON(w, http.StatusOK, map[string]any{"status": "pong"})
		return
	case "issues":
		h.handleIssuesEvent(w, r, body)
	case "issue_comment":
		h.handleIssueCommentEvent(w, r, body)
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": fmt.Sprintf("unsupported event %q", eventType),
		})
	}
}

func (h *WebhookHandler) handleIssuesEvent(w http.ResponseWriter, r *http.Request, body []byte) {
	var payload githubIssuesPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_payload", "failed to decode issues webhook payload")
		return
	}

	if strings.EqualFold(payload.Sender.Type, "Bot") {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": "bot sender ignored",
		})
		return
	}

	triggerLabel := strings.TrimSpace(h.cfg.TriggerLabel)
	triggerMention := strings.TrimSpace(h.cfg.TriggerMention)
	triggerAssignee := strings.TrimSpace(h.cfg.TriggerAssignee)

	var reason string
	switch payload.Action {
	case "labeled":
		if payload.Label != nil && triggerLabel != "" && strings.EqualFold(strings.TrimSpace(payload.Label.Name), triggerLabel) {
			reason = "issue.labeled"
		}
	case "assigned":
		if payload.Assignee != nil && matchesAssignee(payload.Assignee.Login, triggerAssignee) {
			reason = "issue.assigned"
		}
	case "opened":
		if hasMatchingLabel(payload.Issue.Labels, triggerLabel) {
			reason = "issue.opened_labeled"
		} else if containsMention(payload.Issue.Body, triggerMention) {
			reason = "issue.opened_mentioned"
		}
	}

	if reason == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": fmt.Sprintf("issues.%s did not match trigger criteria", payload.Action),
		})
		return
	}

	title := strings.TrimSpace(payload.Issue.Title)
	if title == "" {
		title = fmt.Sprintf("Issue #%d", payload.Issue.Number)
	}

	prompt := buildIssuePrompt(payload.Issue, "")
	h.enqueueWebhookTask(w, r, webhookTaskTrigger{
		Reason:       reason,
		RepoFullName: strings.TrimSpace(payload.Repository.FullName),
		Title:        title,
		Prompt:       prompt,
		IssueURL:     strings.TrimSpace(payload.Issue.HTMLURL),
		Sender:       payload.Sender,
	})
}

func (h *WebhookHandler) handleIssueCommentEvent(w http.ResponseWriter, r *http.Request, body []byte) {
	var payload githubIssueCommentPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_payload", "failed to decode issue_comment webhook payload")
		return
	}

	if payload.Action != "created" {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": fmt.Sprintf("issue_comment.%s ignored", payload.Action),
		})
		return
	}

	if strings.EqualFold(payload.Sender.Type, "Bot") {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": "bot sender ignored",
		})
		return
	}

	triggerMention := strings.TrimSpace(h.cfg.TriggerMention)
	if !containsMention(payload.Comment.Body, triggerMention) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ignored",
			"reason": "comment did not mention trigger handle",
		})
		return
	}

	title := strings.TrimSpace(payload.Issue.Title)
	if title == "" {
		title = fmt.Sprintf("Issue #%d", payload.Issue.Number)
	}

	prompt := buildIssuePrompt(payload.Issue, payload.Comment.Body)
	h.enqueueWebhookTask(w, r, webhookTaskTrigger{
		Reason:       "issue_comment.mentioned",
		RepoFullName: strings.TrimSpace(payload.Repository.FullName),
		Title:        title,
		Prompt:       prompt,
		IssueURL:     strings.TrimSpace(payload.Issue.HTMLURL),
		Sender:       payload.Sender,
	})
}

func (h *WebhookHandler) enqueueWebhookTask(w http.ResponseWriter, r *http.Request, trigger webhookTaskTrigger) {
	if !isValidRepoFullName(trigger.RepoFullName) {
		writeError(w, http.StatusBadRequest, "invalid_payload", "repository.full_name must be in owner/repo format")
		return
	}

	user, err := h.resolveActor(r.Context(), trigger.Sender)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "resolve_user_failed", "failed to resolve webhook task owner")
		return
	}

	var issueURL pgtype.Text
	if trigger.IssueURL != "" {
		issueURL = pgtype.Text{String: trigger.IssueURL, Valid: true}
	}

	var (
		createdTask gen.Task
		createdExec gen.Execution
	)

	err = h.tx.WithPgxTx(r.Context(), func(tx pgx.Tx, q gen.Querier) error {
		var txErr error
		createdTask, txErr = q.CreateTask(r.Context(), gen.CreateTaskParams{
			UserID:         user.ID,
			Title:          trigger.Title,
			Prompt:         trigger.Prompt,
			RepoFullName:   trigger.RepoFullName,
			Status:         workflow.StatusPending,
			GithubIssueUrl: issueURL,
		})
		if txErr != nil {
			return txErr
		}

		createdExec, txErr = q.CreateExecution(r.Context(), gen.CreateExecutionParams{
			TaskID:     createdTask.ID,
			WorkflowID: defaultWorkflowID,
			Status:     workflow.StatusPending,
		})
		if txErr != nil {
			return txErr
		}

		_, txErr = h.enqueuer.InsertTaskTx(r.Context(), tx, queue.ExecuteTaskArgs{
			TaskID:      createdTask.ID,
			ExecutionID: createdExec.ID,
			WorkflowID:  defaultWorkflowID,
		})
		return txErr
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "webhook_enqueue_failed", "failed to create and enqueue webhook task")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":       "queued",
		"trigger":      trigger.Reason,
		"task_id":      createdTask.ID,
		"execution_id": createdExec.ID,
		"task":         toTaskDTO(createdTask),
		"execution":    toExecutionDTO(createdExec),
	})
}

func (h *WebhookHandler) resolveActor(ctx context.Context, sender webhookSender) (gen.User, error) {
	if sender.ID > 0 {
		ghID := strconv.FormatInt(sender.ID, 10)
		user, err := h.queries.GetUserByGithubID(ctx, ghID)
		if err == nil {
			return user, nil
		}
		if !isNotFound(err) {
			return gen.User{}, err
		}

		login := strings.TrimSpace(sender.Login)
		if login == "" {
			login = "github-" + ghID
		}
		return h.queries.CreateUser(ctx, gen.CreateUserParams{
			GithubID:    ghID,
			GithubLogin: login,
			Role:        auth.RoleMember,
		})
	}

	users, err := h.queries.ListUsers(ctx)
	if err != nil {
		return gen.User{}, err
	}
	if len(users) > 0 {
		return users[0], nil
	}

	return h.queries.CreateUser(ctx, gen.CreateUserParams{
		GithubID:    "github-webhook",
		GithubLogin: "github-webhook",
		Role:        auth.RoleMember,
	})
}

func verifyGitHubSignature(secret string, payload []byte, header string) bool {
	if secret == "" || !strings.HasPrefix(header, "sha256=") {
		return false
	}
	providedHex := strings.TrimPrefix(header, "sha256=")
	providedMAC, err := hex.DecodeString(providedHex)
	if err != nil || len(providedMAC) != sha256.Size {
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expectedMAC := mac.Sum(nil)
	return hmac.Equal(providedMAC, expectedMAC)
}

func matchesAssignee(login, target string) bool {
	login = strings.TrimSpace(login)
	target = strings.TrimSpace(target)
	if login == "" || target == "" {
		return false
	}
	return strings.EqualFold(login, target) || strings.EqualFold(login, target+"[bot]")
}

func hasMatchingLabel(labels []webhookLabel, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	for _, l := range labels {
		if strings.EqualFold(strings.TrimSpace(l.Name), target) {
			return true
		}
	}
	return false
}

func containsMention(text, mention string) bool {
	mention = strings.TrimSpace(mention)
	if mention == "" || text == "" {
		return false
	}
	lowerText := strings.ToLower(text)
	lowerMention := strings.ToLower(mention)

	offset := 0
	for {
		idx := strings.Index(lowerText[offset:], lowerMention)
		if idx == -1 {
			return false
		}
		start := offset + idx
		end := start + len(lowerMention)

		prevRune, _ := utf8.DecodeLastRuneInString(lowerText[:start])
		nextRune, _ := utf8.DecodeRuneInString(lowerText[end:])

		validStart := start == 0 || !isHandleChar(prevRune)
		validEnd := end == len(lowerText) || !isHandleChar(nextRune)
		if validStart && validEnd {
			return true
		}
		offset = start + len(lowerMention)
	}
}

func isHandleChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

func buildIssuePrompt(issue webhookIssue, commentBody string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Resolve GitHub issue #%d: %s\n", issue.Number, strings.TrimSpace(issue.Title))
	if body := strings.TrimSpace(issue.Body); body != "" {
		b.WriteString("\nIssue description:\n")
		b.WriteString(body)
		b.WriteString("\n")
	}
	if comment := strings.TrimSpace(commentBody); comment != "" {
		b.WriteString("\nTriggering comment:\n")
		b.WriteString(comment)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}
