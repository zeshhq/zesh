package github_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	ghvcs "github.com/zeshhq/zesh/internal/integration/vcs/github"
	"github.com/zeshhq/zesh/internal/sandbox"
	"github.com/zeshhq/zesh/internal/security"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestMilestone4_EndToEnd_EncryptedCredentialToDraftPR(t *testing.T) {
	ctx := context.Background()

	cipher, err := security.NewCipher(config.SecurityConfig{
		EncryptionKey: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	records := make(map[uuid.UUID]gen.Credential)
	mq := &db.MockQuerier{
		CreateCredentialFunc: func(_ context.Context, arg gen.CreateCredentialParams) (gen.Credential, error) {
			rec := gen.Credential{
				ID:              uuid.New(),
				UserID:          arg.UserID,
				Name:            arg.Name,
				Provider:        arg.Provider,
				KeyID:           arg.KeyID,
				EncryptedSecret: arg.EncryptedSecret,
				Metadata:        arg.Metadata,
				UpdatedAt:       pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
			}
			records[rec.ID] = rec
			return rec, nil
		},
		ListSystemCredentialsFunc: func(context.Context) ([]gen.Credential, error) {
			var out []gen.Credential
			for _, rec := range records {
				if rec.UserID == nil {
					out = append(out, rec)
				}
			}
			return out, nil
		},
		GetSystemCredentialByProviderFunc: func(_ context.Context, provider string) (gen.Credential, error) {
			for _, rec := range records {
				if rec.UserID == nil && rec.Provider == provider {
					return rec, nil
				}
			}
			return gen.Credential{}, pgx.ErrNoRows
		},
	}

	credStore := credential.NewStore(mq, cipher)
	if _, err := credStore.SaveOrgGitHubPAT(ctx, "onboarding", "ghp_e2e_org_token"); err != nil {
		t.Fatalf("SaveOrgGitHubPAT failed: %v", err)
	}

	hc := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			if req.Header.Get("Authorization") != "Bearer ghp_e2e_org_token" {
				t.Fatalf("expected decrypted org PAT on GitHub API request, got %q", req.Header.Get("Authorization"))
			}

			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/repos/zeshhq/zesh":
				_, _ = rec.WriteString(`{"default_branch":"main"}`)
			case req.Method == http.MethodPost && req.URL.Path == "/repos/zeshhq/zesh/pulls":
				var payload map[string]any
				_ = json.NewDecoder(req.Body).Decode(&payload)
				if payload["draft"] != true {
					t.Fatalf("expected draft PR, got %v", payload["draft"])
				}
				rec.WriteHeader(http.StatusCreated)
				_, _ = rec.WriteString(`{"number":7,"html_url":"https://github.com/zeshhq/zesh/pull/7","state":"open","draft":true}`)
			default:
				t.Fatalf("unexpected GitHub API request: %s %s", req.Method, req.URL.Path)
			}
			return rec.Result(), nil
		}),
	}

	vcsClient := ghvcs.NewClient(credStore, ghvcs.WithBaseURL("https://mock.github.local"), ghvcs.WithHTTPClient(hc))
	cloneAuth, err := vcsClient.GetCloneAuth(ctx, "zeshhq/zesh")
	if err != nil {
		t.Fatalf("GetCloneAuth failed: %v", err)
	}

	sb := sandbox.NewMockSandbox("m4-e2e-box")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	sb.SetOnExec(func(_ context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		switch strings.Join(cmd, " ") {
		case "git status --porcelain":
			return &sandbox.ExecResult{ExitCode: 0, Stdout: "M README.md\n"}, nil
		case "git remote get-url origin":
			return &sandbox.ExecResult{ExitCode: 0, Stdout: cloneAuth.CloneURL + "\n"}, nil
		default:
			return &sandbox.ExecResult{ExitCode: 0}, nil
		}
	})

	sbGit := sandbox.NewGit(sb)
	gitAuth := sandbox.GitAuth{Username: cloneAuth.Username, Token: cloneAuth.Token}

	if err := sbGit.Clone(ctx, cloneAuth.CloneURL, "/workspace", "", gitAuth); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}
	if err := sbGit.CreateBranch(ctx, "/workspace", "zesh/m4-change"); err != nil {
		t.Fatalf("CreateBranch failed: %v", err)
	}
	committed, err := sbGit.CommitAll(ctx, "/workspace", "feat: automated change", sandbox.GitAuthor{})
	if err != nil || !committed {
		t.Fatalf("CommitAll failed (committed=%v): %v", committed, err)
	}
	if err := sbGit.Push(ctx, "/workspace", "", "zesh/m4-change", gitAuth); err != nil {
		t.Fatalf("Push failed: %v", err)
	}

	pr, err := vcsClient.CreatePullRequest(ctx, vcs.PRRequest{
		RepoFullName: "zeshhq/zesh",
		Title:        "feat: automated change",
		Body:         "Implemented in sandbox.",
		HeadBranch:   "zesh/m4-change",
		Draft:        true,
		IssueNumber:  7,
	})
	if err != nil {
		t.Fatalf("CreatePullRequest failed: %v", err)
	}
	if pr.Number != 7 || !pr.Draft {
		t.Fatalf("unexpected PR result: %+v", pr)
	}
}
