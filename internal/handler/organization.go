package handler

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
)

// OrganizationHandler serves member management and safe instance configuration endpoints.
type OrganizationHandler struct {
	queries gen.Querier
	cfg     *config.Config
}

// NewOrganizationHandler constructs an OrganizationHandler with mandatory querier and config.
func NewOrganizationHandler(queries gen.Querier, cfg *config.Config) *OrganizationHandler {
	if queries == nil {
		panic("handler: queries cannot be nil")
	}
	if cfg == nil {
		panic("handler: config cannot be nil")
	}
	return &OrganizationHandler{
		queries: queries,
		cfg:     cfg,
	}
}

// ListUsers returns all users registered on this Zesh instance.
func (h *OrganizationHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.queries.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_users_failed", "failed to list users")
		return
	}

	dtos := make([]userDTO, 0, len(users))
	for _, u := range users {
		dtos = append(dtos, toUserDTO(u))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"users": dtos,
	})
}

// UpdateUserRole changes a user's RBAC role while preventing the last owner from demoting themselves.
func (h *OrganizationHandler) UpdateUserRole(w http.ResponseWriter, r *http.Request) {
	actor, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	targetID, err := parseUUIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}

	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !auth.IsValidRole(req.Role) {
		writeError(w, http.StatusBadRequest, "validation_error", "role must be owner, admin, member, or viewer")
		return
	}

	target, err := h.queries.GetUserByID(r.Context(), targetID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "get_user_failed", "failed to fetch user")
		return
	}

	if target.ID == actor.ID && target.Role == auth.RoleOwner && req.Role != auth.RoleOwner {
		allUsers, err := h.queries.ListUsers(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "list_users_failed", "failed to verify owner count")
			return
		}
		ownerCount := 0
		for _, u := range allUsers {
			if u.Role == auth.RoleOwner {
				ownerCount++
			}
		}
		if ownerCount <= 1 {
			writeError(w, http.StatusConflict, "last_owner", "cannot demote the last owner")
			return
		}
	}

	updated, err := h.queries.UpdateUserRole(r.Context(), gen.UpdateUserRoleParams{
		ID:   targetID,
		Role: req.Role,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_role_failed", fmt.Sprintf("failed to update role: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": toUserDTO(updated),
	})
}

// GetSettings exposes non-secret instance settings for administrative inspection.
func (h *OrganizationHandler) GetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": map[string]any{
			"app_env":                 h.cfg.App.Env,
			"agent_provider":          h.cfg.Agent.Provider,
			"agent_model":             h.cfg.Agent.Model,
			"agent_thinking_level":    h.cfg.Agent.ThinkingLevel,
			"agent_max_iterations":    h.cfg.Agent.MaxIterations,
			"sandbox_runner_image":    h.cfg.Sandbox.RunnerImage,
			"workflow_verify_command":     h.cfg.Workflow.VerifyCommand,
			"workflow_playwright_enabled": h.cfg.Workflow.PlaywrightEnabled,
			"workflow_draft_pr":           h.cfg.Workflow.DraftPR,
			"agent_api_key_configured":    strings.TrimSpace(h.cfg.Agent.APIKey) != "",
			"github_oauth_configured":     h.cfg.Auth.GitHubClientID != "" && h.cfg.Auth.GitHubClientSecret != "",
			"github_webhook_configured":   strings.TrimSpace(h.cfg.Webhook.GitHubSecret) != "",
			"dev_auth_enabled":            h.cfg.Auth.DevAuthEnabled && h.cfg.App.Env != config.EnvProduction,
		},
	})
}
