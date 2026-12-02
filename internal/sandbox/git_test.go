package sandbox

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestGit_CloneBranchCommitPush_Workflow(t *testing.T) {
	ctx := context.Background()
	sb := NewMockSandbox("git-test-box")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	type capturedCall struct {
		cmd     []string
		workDir string
		env     []string
	}
	var calls []capturedCall

	sb.SetOnExec(func(_ context.Context, cmd []string, opts ExecOpts) (*ExecResult, error) {
		calls = append(calls, capturedCall{cmd: cmd, workDir: opts.WorkingDir, env: opts.Env})

		joined := strings.Join(cmd, " ")
		switch joined {
		case "git status --porcelain":
			return &ExecResult{ExitCode: 0, Stdout: " M main.go\n"}, nil
		case "git remote get-url origin":
			return &ExecResult{ExitCode: 0, Stdout: "https://github.com/zeshhq/demo.git\n"}, nil
		default:
			return &ExecResult{ExitCode: 0}, nil
		}
	})

	g := NewGit(sb)
	auth := GitAuth{Username: "x-access-token", Token: "ghs_ephemeral_token_999"}

	if err := g.Clone(ctx, "https://github.com/zeshhq/demo.git", "/workspace/repo", "main", auth); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	if err := g.CreateBranch(ctx, "/workspace/repo", "zesh/fix-42"); err != nil {
		t.Fatalf("CreateBranch failed: %v", err)
	}

	committed, err := g.CommitAll(ctx, "/workspace/repo", "fix: handle nil pointer", GitAuthor{})
	if err != nil {
		t.Fatalf("CommitAll failed: %v", err)
	}
	if !committed {
		t.Fatalf("expected committed=true when git status reports changes")
	}

	if err := g.Push(ctx, "/workspace/repo", "", "zesh/fix-42", auth); err != nil {
		t.Fatalf("Push failed: %v", err)
	}

	if len(calls) != 7 {
		t.Fatalf("expected 7 git exec calls, got %d", len(calls))
	}

	// Verify clone command keeps token out of CLI args and injects scoped GIT_CONFIG_* header.
	cloneCall := calls[0]
	if strings.Contains(strings.Join(cloneCall.cmd, " "), auth.Token) {
		t.Fatalf("token leaked into git clone CLI arguments")
	}
	wantHeader := "GIT_CONFIG_KEY_0=http.https://github.com/.extraHeader"
	wantVal := "GIT_CONFIG_VALUE_0=Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+auth.Token))
	assertHasEnv(t, cloneCall.env, "GIT_TERMINAL_PROMPT=0")
	assertHasEnv(t, cloneCall.env, "GIT_CONFIG_COUNT=1")
	assertHasEnv(t, cloneCall.env, wantHeader)
	assertHasEnv(t, cloneCall.env, wantVal)

	// Verify default bot author was applied on commit.
	commitCall := calls[4]
	if !strings.Contains(strings.Join(commitCall.cmd, " "), "user.name="+defaultAuthorName) {
		t.Fatalf("expected default author name in commit call: %v", commitCall.cmd)
	}

	// Verify push injects scoped auth header as well.
	pushCall := calls[6]
	assertHasEnv(t, pushCall.env, wantHeader)
	assertHasEnv(t, pushCall.env, wantVal)
}

func TestGit_CommitAll_CleanTreeIsNoOp(t *testing.T) {
	ctx := context.Background()
	sb := NewMockSandbox("clean-tree")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	sb.SetOnExec(func(_ context.Context, cmd []string, _ ExecOpts) (*ExecResult, error) {
		if strings.Join(cmd, " ") == "git commit -m noop" {
			t.Fatalf("git commit should not run when status is clean")
		}
		return &ExecResult{ExitCode: 0}, nil
	})

	g := NewGit(sb)
	committed, err := g.CommitAll(ctx, "/workspace", "noop", GitAuthor{})
	if err != nil {
		t.Fatalf("CommitAll failed: %v", err)
	}
	if committed {
		t.Fatalf("expected committed=false for clean working tree")
	}
}

func TestGit_ErrorRedactsSecretAndValidation(t *testing.T) {
	ctx := context.Background()
	sb := NewMockSandbox("err-box")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	secret := "ghp_super_secret_token"
	sb.SetOnExec(func(_ context.Context, _ []string, _ ExecOpts) (*ExecResult, error) {
		return &ExecResult{
			ExitCode: 128,
			Stderr:   "fatal: authentication failed for " + secret,
		}, nil
	})

	g := NewGit(sb)
	err := g.Clone(ctx, "https://github.com/zeshhq/private.git", "/workspace", "", GitAuth{Token: secret})
	if !errors.Is(err, ErrGitCommand) {
		t.Fatalf("expected ErrGitCommand, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in error message: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted marker in error message: %v", err)
	}

	if err := g.Clone(ctx, "", "/workspace", "", GitAuth{}); !errors.Is(err, ErrGitInvalidInput) {
		t.Fatalf("expected ErrGitInvalidInput for empty clone URL, got %v", err)
	}
	if err := g.CreateBranch(ctx, "/workspace", ""); !errors.Is(err, ErrGitInvalidInput) {
		t.Fatalf("expected ErrGitInvalidInput for empty branch, got %v", err)
	}
	if _, err := g.CommitAll(ctx, "/workspace", "", GitAuthor{}); !errors.Is(err, ErrGitInvalidInput) {
		t.Fatalf("expected ErrGitInvalidInput for empty commit message, got %v", err)
	}
	if err := g.Push(ctx, "/workspace", "origin", "", GitAuth{}); !errors.Is(err, ErrGitInvalidInput) {
		t.Fatalf("expected ErrGitInvalidInput for empty push branch, got %v", err)
	}
}

func assertHasEnv(t *testing.T, env []string, want string) {
	t.Helper()
	for _, entry := range env {
		if entry == want {
			return
		}
	}
	t.Fatalf("expected env %q in %v", want, env)
}
