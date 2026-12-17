package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zeshhq/zesh/internal/integration/credential"
)

func TestCheckConnection_NotConfigured(t *testing.T) {
	resolver := &credential.MockResolver{
		ResolveOrgGitHubFunc: func(_ context.Context) (*credential.GitHubCredential, error) {
			return nil, credential.ErrCredentialNotFound
		},
	}

	c := NewClient(resolver)
	status, err := c.CheckConnection(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if status.Connected {
		t.Fatalf("expected Connected=false, got true")
	}
}

func TestDiscovery_PATFlow(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      "octocat",
				"type":       "User",
				"avatar_url": "https://avatars.example/octocat",
			})
		case "/user/repos":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"full_name":         "octocat/zesh",
					"name":              "zesh",
					"owner":             map[string]any{"login": "octocat"},
					"description":       "Autonomous engineering platform",
					"private":           true,
					"default_branch":    "main",
					"language":          "Go",
					"html_url":          "https://github.com/octocat/zesh",
					"open_issues_count": 4,
					"archived":          false,
					"pushed_at":         now.Format(time.RFC3339),
				},
				{
					"full_name": "octocat/archived-repo",
					"name":      "archived-repo",
					"owner":     map[string]any{"login": "octocat"},
					"archived":  true,
				},
			})
		case "/repos/octocat/zesh":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"default_branch": "main",
			})
		case "/repos/octocat/zesh/branches":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "develop", "protected": false},
				{"name": "main", "protected": true},
			})
		case "/repos/octocat/zesh/issues":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"number":   42,
					"title":    "Improve GitHub onboarding",
					"body":     "Make it 1-click like Linear",
					"html_url": "https://github.com/octocat/zesh/issues/42",
					"state":    "open",
					"user":     map[string]any{"login": "octocat"},
					"labels":   []map[string]any{{"name": "ux"}},
				},
				{
					"number":       43,
					"title":        "PR should be ignored",
					"pull_request": map[string]any{"url": "https://api.github.com/repos/octocat/zesh/pulls/43"},
				},
			})
		case "/app-manifests/test-code/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             123456,
				"slug":           "zesh-dev-agent",
				"name":           "Zesh Dev Agent",
				"pem":            "-----BEGIN RSA PRIVATE KEY-----\ntest\n-----END RSA PRIVATE KEY-----",
				"webhook_secret": "whsec_test",
				"html_url":       "https://github.com/apps/zesh-dev-agent",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	resolver := &credential.MockResolver{
		ResolveOrgGitHubFunc: func(_ context.Context) (*credential.GitHubCredential, error) {
			return &credential.GitHubCredential{
				Method: credential.GitHubAuthPAT,
				Token:  "ghp_test_token",
			}, nil
		},
	}

	c := NewClient(resolver, WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	status, err := c.CheckConnection(context.Background())
	if err != nil {
		t.Fatalf("CheckConnection failed: %v", err)
	}
	if !status.Connected || status.AccountLogin != "octocat" || status.RepoCount != 2 {
		t.Fatalf("unexpected status: %+v", status)
	}

	repos, err := c.ListRepositories(context.Background(), "zesh")
	if err != nil {
		t.Fatalf("ListRepositories failed: %v", err)
	}
	if len(repos) != 1 || repos[0].FullName != "octocat/zesh" {
		t.Fatalf("unexpected repos: %+v", repos)
	}

	branches, err := c.ListBranches(context.Background(), "octocat/zesh")
	if err != nil {
		t.Fatalf("ListBranches failed: %v", err)
	}
	if len(branches) != 2 || branches[0].Name != "main" || !branches[0].IsDefault {
		t.Fatalf("expected main first as default, got %+v", branches)
	}

	issues, err := c.ListIssues(context.Background(), "octocat/zesh", "onboarding")
	if err != nil {
		t.Fatalf("ListIssues failed: %v", err)
	}
	if len(issues) != 1 || issues[0].Number != 42 {
		t.Fatalf("expected only issue #42, got %+v", issues)
	}

	manifestCreds, err := c.CompleteAppManifest(context.Background(), "test-code")
	if err != nil {
		t.Fatalf("CompleteAppManifest failed: %v", err)
	}
	if manifestCreds.AppID != 123456 || manifestCreds.Slug != "zesh-dev-agent" {
		t.Fatalf("unexpected manifest creds: %+v", manifestCreds)
	}
}
