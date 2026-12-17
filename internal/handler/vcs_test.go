package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
)

func TestVCSHandler_StatusAndDiscovery(t *testing.T) {
	mockVCS := &vcs.MockDiscoveryProvider{
		CheckConnectionFunc: func(_ context.Context) (*vcs.ConnectionStatus, error) {
			return &vcs.ConnectionStatus{
				Connected:    true,
				Method:       "github_pat",
				AccountLogin: "octocat",
				RepoCount:    3,
			}, nil
		},
		ListRepositoriesFunc: func(_ context.Context, query string) ([]vcs.Repository, error) {
			return []vcs.Repository{
				{FullName: "octocat/zesh", Name: "zesh", Owner: "octocat", DefaultBranch: "main"},
			}, nil
		},
		ListBranchesFunc: func(_ context.Context, repo string) ([]vcs.Branch, error) {
			if repo != "octocat/zesh" {
				t.Fatalf("unexpected repo: %s", repo)
			}
			return []vcs.Branch{{Name: "main", IsDefault: true}}, nil
		},
		ListIssuesFunc: func(_ context.Context, repo, query string) ([]vcs.Issue, error) {
			return []vcs.Issue{{Number: 12, Title: "Fix onboarding"}}, nil
		},
	}

	h := NewVCSHandler(mockVCS, &credential.MockResolver{}, false)

	t.Run("status", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/vcs/status", nil)
		rec := httptest.NewRecorder()
		h.Status(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var out vcs.ConnectionStatus
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if !out.Connected || out.AccountLogin != "octocat" {
			t.Fatalf("unexpected status: %+v", out)
		}
	})

	t.Run("repositories", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/vcs/repositories?q=zesh", nil)
		rec := httptest.NewRecorder()
		h.ListRepositories(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "octocat/zesh") {
			t.Fatalf("expected repo in response, got %s", rec.Body.String())
		}
	})

	t.Run("branches and issues", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/vcs/repositories/{owner}/{repo}/branches", h.ListBranches)
		mux.HandleFunc("GET /api/v1/vcs/repositories/{owner}/{repo}/issues", h.ListIssues)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/vcs/repositories/octocat/zesh/branches", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"main"`) {
			t.Fatalf("unexpected branches response: %d %s", rec.Code, rec.Body.String())
		}

		req2 := httptest.NewRequest(http.MethodGet, "/api/v1/vcs/repositories/octocat/zesh/issues", nil)
		rec2 := httptest.NewRecorder()
		mux.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "Fix onboarding") {
			t.Fatalf("unexpected issues response: %d %s", rec2.Code, rec2.Body.String())
		}
	})
}

func TestVCSHandler_ManifestFlowEndToEnd(t *testing.T) {
	var savedApp credential.SaveGitHubAppRequest
	mockCreds := &credential.MockResolver{
		SaveOrgGitHubAppFunc: func(_ context.Context, req credential.SaveGitHubAppRequest) (gen.Credential, error) {
			savedApp = req
			return gen.Credential{Name: req.Name, Provider: credential.ProviderGitHubApp}, nil
		},
	}
	mockVCS := &vcs.MockDiscoveryProvider{
		CompleteAppManifestFunc: func(_ context.Context, code string) (*vcs.ManifestAppCredentials, error) {
			if code != "gh_temp_code" {
				t.Fatalf("unexpected code: %s", code)
			}
			return &vcs.ManifestAppCredentials{
				AppID: 9988,
				Slug:  "zesh-test-app",
				PEM:   "-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----",
			}, nil
		},
	}

	h := NewVCSHandler(mockVCS, mockCreds, false)

	cfgReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/vcs/github/manifest-config", nil)
	cfgRec := httptest.NewRecorder()
	h.ManifestConfig(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", cfgRec.Code)
	}
	var cfgResp struct {
		ActionURL string `json:"action_url"`
		Manifest  string `json:"manifest"`
	}
	if err := json.NewDecoder(cfgRec.Body).Decode(&cfgResp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	var stateCookie *http.Cookie
	for _, c := range cfgRec.Result().Cookies() {
		if c.Name == manifestStateCookie {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatalf("expected %s cookie", manifestStateCookie)
	}

	cbReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/vcs/github/manifest/callback?code=gh_temp_code&state="+stateCookie.Value, nil)
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	h.ManifestCallback(cbRec, cbReq)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect to install URL, got %d", cbRec.Code)
	}
	if loc := cbRec.Header().Get("Location"); loc != "https://github.com/apps/zesh-test-app/installations/new" {
		t.Fatalf("unexpected redirect location: %s", loc)
	}

	var pendingCookie *http.Cookie
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == pendingAppCookie {
			pendingCookie = c
		}
	}
	if pendingCookie == nil {
		t.Fatalf("expected %s cookie", pendingAppCookie)
	}

	instReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/vcs/github/install/callback?installation_id=777111&setup_action=install", nil)
	instReq.AddCookie(pendingCookie)
	instRec := httptest.NewRecorder()
	h.InstallCallback(instRec, instReq)
	if instRec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect back to onboarding, got %d", instRec.Code)
	}
	if loc := instRec.Header().Get("Location"); loc != "/onboarding?github=connected" {
		t.Fatalf("unexpected final redirect: %s", loc)
	}
	if savedApp.AppID != 9988 || savedApp.InstallationID != 777111 {
		t.Fatalf("unexpected saved app: %+v", savedApp)
	}
}
