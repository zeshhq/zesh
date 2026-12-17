package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
)

const (
	manifestStateCookie = "zesh_gh_manifest_state"
	pendingAppCookie    = "zesh_gh_pending_app"
	manifestTTL         = 15 * time.Minute
)

type pendingGitHubApp struct {
	appID     int64
	slug      string
	pem       string
	expiresAt time.Time
}

// VCSHandler serves live GitHub discovery endpoints and the 1-click GitHub App Manifest flow.
type VCSHandler struct {
	discovery    vcs.DiscoveryProvider
	creds        credential.Resolver
	cookieSecure bool

	mu          sync.Mutex
	pendingApps map[string]pendingGitHubApp
}

// NewVCSHandler constructs a VCSHandler with its required discovery provider and credential resolver.
func NewVCSHandler(discovery vcs.DiscoveryProvider, creds credential.Resolver, cookieSecure bool) *VCSHandler {
	if discovery == nil {
		panic("handler: vcs discovery provider cannot be nil")
	}
	if creds == nil {
		panic("handler: credential resolver cannot be nil")
	}
	return &VCSHandler{
		discovery:    discovery,
		creds:        creds,
		cookieSecure: cookieSecure,
		pendingApps:  make(map[string]pendingGitHubApp),
	}
}

// Status reports whether GitHub is connected, the authenticated identity, and accessible repo count.
func (h *VCSHandler) Status(w http.ResponseWriter, r *http.Request) {
	status, err := h.discovery.CheckConnection(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "vcs_status_failed", "failed to check GitHub connection")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// ListRepositories returns repositories accessible to the configured GitHub App or PAT.
func (h *VCSHandler) ListRepositories(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	repos, err := h.discovery.ListRepositories(r.Context(), query)
	if err != nil {
		if errors.Is(err, credential.ErrCredentialNotFound) {
			writeJSON(w, http.StatusOK, map[string]any{
				"connected":    false,
				"repositories": []vcs.Repository{},
			})
			return
		}
		writeError(w, http.StatusBadGateway, "vcs_list_repos_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"connected":    true,
		"repositories": repos,
	})
}

// ListBranches returns branches for a discovered repository.
func (h *VCSHandler) ListBranches(w http.ResponseWriter, r *http.Request) {
	repoFullName := strings.TrimSpace(r.PathValue("owner")) + "/" + strings.TrimSpace(r.PathValue("repo"))
	branches, err := h.discovery.ListBranches(r.Context(), repoFullName)
	if err != nil {
		if errors.Is(err, vcs.ErrInvalidRepo) {
			writeError(w, http.StatusBadRequest, "invalid_repo", err.Error())
			return
		}
		if errors.Is(err, credential.ErrCredentialNotFound) {
			writeError(w, http.StatusPreconditionFailed, "vcs_not_configured", "GitHub is not connected")
			return
		}
		writeError(w, http.StatusBadGateway, "vcs_list_branches_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"branches": branches,
	})
}

// ListIssues returns open issues for a discovered repository.
func (h *VCSHandler) ListIssues(w http.ResponseWriter, r *http.Request) {
	repoFullName := strings.TrimSpace(r.PathValue("owner")) + "/" + strings.TrimSpace(r.PathValue("repo"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	issues, err := h.discovery.ListIssues(r.Context(), repoFullName, query)
	if err != nil {
		if errors.Is(err, vcs.ErrInvalidRepo) {
			writeError(w, http.StatusBadRequest, "invalid_repo", err.Error())
			return
		}
		if errors.Is(err, credential.ErrCredentialNotFound) {
			writeError(w, http.StatusPreconditionFailed, "vcs_not_configured", "GitHub is not connected")
			return
		}
		writeError(w, http.StatusBadGateway, "vcs_list_issues_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"issues": issues,
	})
}

// ManifestConfig generates a pre-filled GitHub App Manifest payload for 1-click GitHub App setup.
func (h *VCSHandler) ManifestConfig(w http.ResponseWriter, r *http.Request) {
	state, err := randomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "manifest_state_failed", "failed to initialize GitHub setup state")
		return
	}

	org := strings.TrimSpace(r.URL.Query().Get("org"))
	origin := requestOrigin(r)
	isLocal := strings.Contains(origin, "localhost") || strings.Contains(origin, "127.0.0.1")

	manifest := map[string]any{
		"name":            "Zesh Engineering Agent",
		"url":             origin,
		"redirect_url":    origin + "/api/v1/vcs/github/manifest/callback",
		"setup_url":       origin + "/api/v1/vcs/github/install/callback",
		"setup_on_update": true,
		"public":          false,
		"hook_attributes": map[string]any{
			"url":    origin + "/api/v1/webhooks/github",
			"active": !isLocal,
		},
		"default_permissions": map[string]string{
			"contents":      "write",
			"pull_requests": "write",
			"issues":        "write",
			"metadata":      "read",
		},
		"default_events": []string{"issues", "issue_comment"},
	}

	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "manifest_encode_failed", "failed to build GitHub App manifest")
		return
	}

	actionURL := fmt.Sprintf("https://github.com/settings/apps/new?state=%s", url.QueryEscape(state))
	if org != "" {
		actionURL = fmt.Sprintf("https://github.com/organizations/%s/settings/apps/new?state=%s", url.PathEscape(org), url.QueryEscape(state))
	}

	http.SetCookie(w, &http.Cookie{
		Name:     manifestStateCookie,
		Value:    state,
		Path:     "/",
		MaxAge:   int(manifestTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.cookieSecure,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"action_url": actionURL,
		"manifest":   string(manifestJSON),
	})
}

// ManifestCallback exchanges GitHub's temporary manifest code for app credentials
// and redirects straight to the GitHub App installation screen so the user selects repositories.
func (h *VCSHandler) ManifestCallback(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))

	stateCookie, err := r.Cookie(manifestStateCookie)
	if err != nil || state == "" || stateCookie.Value != state {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("Invalid or expired GitHub setup session. Please try again."), http.StatusFound)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     manifestStateCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.cookieSecure,
	})

	if code == "" {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("Missing GitHub App authorization code."), http.StatusFound)
		return
	}

	appCreds, err := h.discovery.CompleteAppManifest(r.Context(), code)
	if err != nil {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("Failed to register GitHub App: "+err.Error()), http.StatusFound)
		return
	}

	pendingKey, err := randomHex(24)
	if err != nil {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("Failed to store pending GitHub App."), http.StatusFound)
		return
	}

	h.storePendingApp(pendingKey, pendingGitHubApp{
		appID:     appCreds.AppID,
		slug:      appCreds.Slug,
		pem:       appCreds.PEM,
		expiresAt: time.Now().Add(manifestTTL),
	})

	http.SetCookie(w, &http.Cookie{
		Name:     pendingAppCookie,
		Value:    pendingKey,
		Path:     "/",
		MaxAge:   int(manifestTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.cookieSecure,
	})

	installURL := fmt.Sprintf("https://github.com/apps/%s/installations/new", url.PathEscape(appCreds.Slug))
	http.Redirect(w, r, installURL, http.StatusFound)
}

// InstallCallback finalizes the GitHub App setup by binding the newly installed
// installation_id to the pending (or existing) GitHub App credentials.
func (h *VCSHandler) InstallCallback(w http.ResponseWriter, r *http.Request) {
	rawInstID := strings.TrimSpace(r.URL.Query().Get("installation_id"))
	instID, err := strconv.ParseInt(rawInstID, 10, 64)
	if err != nil || instID <= 0 {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("Invalid GitHub installation ID."), http.StatusFound)
		return
	}

	var (
		appID int64
		pem   []byte
	)

	if c, err := r.Cookie(pendingAppCookie); err == nil && c.Value != "" {
		if pending, ok := h.takePendingApp(c.Value); ok {
			appID = pending.appID
			pem = []byte(pending.pem)
		}
		http.SetCookie(w, &http.Cookie{
			Name:     pendingAppCookie,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   h.cookieSecure,
		})
	}

	if appID == 0 {
		existing, err := h.creds.ResolveOrgGitHub(r.Context())
		if err == nil && existing != nil && existing.Method == credential.GitHubAuthApp {
			appID = existing.AppID
			pem = existing.PrivateKeyPEM
		}
	}

	if appID == 0 || len(pem) == 0 {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("GitHub App setup session expired. Please restart connection."), http.StatusFound)
		return
	}

	_, err = h.creds.SaveOrgGitHubApp(r.Context(), credential.SaveGitHubAppRequest{
		Name:           credential.DefaultCredentialName,
		AppID:          appID,
		InstallationID: instID,
		PrivateKeyPEM:  pem,
	})
	if err != nil {
		http.Redirect(w, r, "/onboarding?github_error="+url.QueryEscape("Failed to save GitHub App credential."), http.StatusFound)
		return
	}

	http.Redirect(w, r, "/onboarding?github=connected", http.StatusFound)
}

func (h *VCSHandler) storePendingApp(key string, app pendingGitHubApp) {
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, v := range h.pendingApps {
		if now.After(v.expiresAt) {
			delete(h.pendingApps, k)
		}
	}
	h.pendingApps[key] = app
}

func (h *VCSHandler) takePendingApp(key string) (pendingGitHubApp, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	app, ok := h.pendingApps[key]
	if !ok {
		return pendingGitHubApp{}, false
	}
	delete(h.pendingApps, key)
	if time.Now().After(app.expiresAt) {
		return pendingGitHubApp{}, false
	}
	return app, true
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return fmt.Sprintf("%s://%s", scheme, host)
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
