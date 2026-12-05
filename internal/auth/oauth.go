package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
	"golang.org/x/oauth2"
	oauth2github "golang.org/x/oauth2/github"
)

// GitHubProfile represents the normalized identity fetched from GitHub OAuth.
type GitHubProfile struct {
	ID    string
	Login string
	Email string
}

// GitHubClient abstracts GitHub OAuth redirects, token exchange, and profile lookup.
type GitHubClient interface {
	Configured() bool
	AuthCodeURL(state string) string
	ExchangeProfile(ctx context.Context, code string) (*GitHubProfile, error)
}

// OAuthGitHubClient implements GitHubClient using golang.org/x/oauth2 and GitHub REST v3.
type OAuthGitHubClient struct {
	oauthCfg   *oauth2.Config
	apiBaseURL string
	httpClient *http.Client
}

var _ GitHubClient = (*OAuthGitHubClient)(nil)

// NewOAuthGitHubClient builds a GitHub OAuth client from AuthConfig.
func NewOAuthGitHubClient(cfg config.AuthConfig) *OAuthGitHubClient {
	return &OAuthGitHubClient{
		oauthCfg: &oauth2.Config{
			ClientID:     cfg.GitHubClientID,
			ClientSecret: cfg.GitHubClientSecret,
			RedirectURL:  cfg.GitHubCallbackURL,
			Scopes:       []string{"read:user", "user:email"},
			Endpoint:     oauth2github.Endpoint,
		},
		apiBaseURL: "https://api.github.com",
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

// Configured reports whether GitHub OAuth client credentials are present.
func (c *OAuthGitHubClient) Configured() bool {
	return c.oauthCfg != nil && c.oauthCfg.ClientID != "" && c.oauthCfg.ClientSecret != ""
}

// AuthCodeURL returns the GitHub authorization redirect URL for the given CSRF state.
func (c *OAuthGitHubClient) AuthCodeURL(state string) string {
	return c.oauthCfg.AuthCodeURL(state)
}

// ExchangeProfile exchanges the authorization code for an access token and fetches
// the authenticated user's GitHub ID, login, and primary email.
func (c *OAuthGitHubClient) ExchangeProfile(ctx context.Context, code string) (*GitHubProfile, error) {
	if !c.Configured() {
		return nil, errors.New("github oauth is not configured")
	}

	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.httpClient)
	token, err := c.oauthCfg.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange github oauth code: %w", err)
	}

	var ghUser struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Email string `json:"email"`
	}
	if err := c.fetchJSON(ctx, token.AccessToken, "/user", &ghUser); err != nil {
		return nil, fmt.Errorf("fetch github user profile: %w", err)
	}
	if ghUser.ID <= 0 || ghUser.Login == "" {
		return nil, errors.New("github profile missing required id or login")
	}

	email := strings.TrimSpace(ghUser.Email)
	if email == "" {
		email, _ = c.fetchPrimaryEmail(ctx, token.AccessToken)
	}

	return &GitHubProfile{
		ID:    strconv.FormatInt(ghUser.ID, 10),
		Login: ghUser.Login,
		Email: email,
	}, nil
}

func (c *OAuthGitHubClient) fetchPrimaryEmail(ctx context.Context, accessToken string) (string, error) {
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := c.fetchJSON(ctx, accessToken, "/user/emails", &emails); err != nil {
		return "", err
	}
	for _, entry := range emails {
		if entry.Primary && entry.Verified {
			return entry.Email, nil
		}
	}
	for _, entry := range emails {
		if entry.Verified {
			return entry.Email, nil
		}
	}
	return "", nil
}

func (c *OAuthGitHubClient) fetchJSON(ctx context.Context, accessToken, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.apiBaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "zesh-platform")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("github api %s returned %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return json.NewDecoder(resp.Body).Decode(dst)
}

// Handler serves GitHub OAuth, local development login, logout, and current-user endpoints.
type Handler struct {
	cfg      config.AuthConfig
	appEnv   config.Environment
	sessions *SessionManager
	queries  gen.Querier
	github   GitHubClient
}

// NewHandler constructs an auth Handler with all mandatory dependencies.
func NewHandler(
	cfg config.AuthConfig,
	appEnv config.Environment,
	sessions *SessionManager,
	queries gen.Querier,
	github GitHubClient,
) *Handler {
	if sessions == nil {
		panic("auth: session manager cannot be nil")
	}
	if queries == nil {
		panic("auth: querier cannot be nil")
	}
	if github == nil {
		panic("auth: github client cannot be nil")
	}
	return &Handler{
		cfg:      cfg,
		appEnv:   appEnv,
		sessions: sessions,
		queries:  queries,
		github:   github,
	}
}

// HandleGitHubLogin redirects the client to GitHub's OAuth authorization endpoint.
func (h *Handler) HandleGitHubLogin(w http.ResponseWriter, r *http.Request) {
	if !h.github.Configured() {
		writeAuthError(w, http.StatusServiceUnavailable, "oauth_not_configured", "GitHub OAuth client credentials are not configured")
		return
	}

	state, err := h.sessions.IssueOAuthState(w)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "internal_error", "failed to initialize oauth state")
		return
	}

	http.Redirect(w, r, h.github.AuthCodeURL(state), http.StatusFound)
}

// HandleGitHubCallback validates OAuth state, exchanges the code for a GitHub profile,
// upserts the local user record, and sets a signed session cookie.
func (h *Handler) HandleGitHubCallback(w http.ResponseWriter, r *http.Request) {
	if !h.github.Configured() {
		writeAuthError(w, http.StatusServiceUnavailable, "oauth_not_configured", "GitHub OAuth client credentials are not configured")
		return
	}

	if errMsg := r.URL.Query().Get("error"); errMsg != "" {
		writeAuthError(w, http.StatusBadRequest, "oauth_denied", errMsg)
		return
	}

	state := r.URL.Query().Get("state")
	if err := h.sessions.VerifyOAuthState(w, r, state); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_state", "oauth state verification failed")
		return
	}

	code := r.URL.Query().Get("code")
	if strings.TrimSpace(code) == "" {
		writeAuthError(w, http.StatusBadRequest, "missing_code", "oauth authorization code is required")
		return
	}

	profile, err := h.github.ExchangeProfile(r.Context(), code)
	if err != nil {
		writeAuthError(w, http.StatusBadGateway, "oauth_exchange_failed", "failed to authenticate with GitHub")
		return
	}

	user, err := h.upsertUser(r.Context(), profile.ID, profile.Login, profile.Email, "")
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "user_upsert_failed", "failed to persist user account")
		return
	}

	if err := h.sessions.IssueSession(w, user.ID); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "session_error", "failed to issue session cookie")
		return
	}

	if r.URL.Query().Get("format") == "json" || strings.Contains(r.Header.Get("Accept"), "application/json") {
		writeJSONUser(w, http.StatusOK, user)
		return
	}

	http.Redirect(w, r, "/", http.StatusFound)
}

// HandleDevLogin issues a session cookie in non-production environments when DevAuthEnabled
// is set, allowing local development and API testing without registering a GitHub OAuth app.
func (h *Handler) HandleDevLogin(w http.ResponseWriter, r *http.Request) {
	if h.appEnv == config.EnvProduction || !h.cfg.DevAuthEnabled {
		writeAuthError(w, http.StatusForbidden, "dev_auth_disabled", "development login is disabled")
		return
	}

	var req struct {
		GithubLogin string `json:"github_login"`
		Email       string `json:"email"`
		Role        string `json:"role"`
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		decErr := json.NewDecoder(r.Body).Decode(&req)
		if decErr != nil && !errors.Is(decErr, io.EOF) {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid JSON request body")
			return
		}
	}

	login := strings.TrimSpace(req.GithubLogin)
	if login == "" {
		login = "dev-owner"
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		email = login + "@localhost"
	}
	role := strings.TrimSpace(req.Role)
	if role != "" && !IsValidRole(role) {
		writeAuthError(w, http.StatusBadRequest, "invalid_role", "role must be owner, admin, member, or viewer")
		return
	}

	user, err := h.upsertUser(r.Context(), "dev-"+login, login, email, role)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "user_upsert_failed", "failed to create dev user")
		return
	}

	if err := h.sessions.IssueSession(w, user.ID); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "session_error", "failed to issue session cookie")
		return
	}

	writeJSONUser(w, http.StatusOK, user)
}

// HandleLogout clears the user's session cookie.
func (h *Handler) HandleLogout(w http.ResponseWriter, _ *http.Request) {
	h.sessions.ClearSession(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "logged_out"})
}

// HandleMe returns the currently authenticated user profile.
func (h *Handler) HandleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	writeJSONUser(w, http.StatusOK, user)
}

// HandleProviders reports which authentication methods are enabled on this instance.
func (h *Handler) HandleProviders(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]bool{
		"github_oauth_configured": h.github.Configured(),
		"dev_auth_enabled":        h.appEnv != config.EnvProduction && h.cfg.DevAuthEnabled,
	})
}

func (h *Handler) upsertUser(ctx context.Context, githubID, login, email, requestedRole string) (gen.User, error) {
	var emailText pgtype.Text
	if email != "" {
		emailText = pgtype.Text{String: email, Valid: true}
	}

	existing, err := h.queries.GetUserByGithubID(ctx, githubID)
	if err == nil {
		updated, err := h.queries.UpdateUserProfile(ctx, gen.UpdateUserProfileParams{
			ID:          existing.ID,
			GithubLogin: login,
			Email:       emailText,
		})
		if err != nil {
			return gen.User{}, err
		}
		if requestedRole != "" && updated.Role != requestedRole {
			return h.queries.UpdateUserRole(ctx, gen.UpdateUserRoleParams{
				ID:   updated.ID,
				Role: requestedRole,
			})
		}
		return updated, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, sql.ErrNoRows) {
		return gen.User{}, err
	}

	role := requestedRole
	if role == "" {
		count, err := h.queries.CountUsers(ctx)
		if err != nil {
			return gen.User{}, err
		}
		if count == 0 {
			role = RoleOwner
		} else {
			role = RoleMember
		}
	}

	return h.queries.CreateUser(ctx, gen.CreateUserParams{
		GithubID:    githubID,
		GithubLogin: login,
		Email:       emailText,
		Role:        role,
	})
}

func writeJSONUser(w http.ResponseWriter, status int, u gen.User) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user": map[string]any{
			"id":           u.ID,
			"github_id":    u.GithubID,
			"github_login": u.GithubLogin,
			"email":        u.Email.String,
			"role":         u.Role,
			"created_at":   u.CreatedAt.Time,
		},
	})
}
