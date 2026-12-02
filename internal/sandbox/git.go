package sandbox

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	defaultWorkspaceDir = "/workspace"
	defaultAuthorName   = "Zesh Bot"
	defaultAuthorEmail  = "zesh-bot@users.noreply.github.com"
)

var (
	ErrGitInvalidInput = errors.New("sandbox: invalid git parameters")
	ErrGitCommand      = errors.New("sandbox: git command failed")
)

// GitAuth carries HTTPS credentials injected transiently via Git environment variables.
type GitAuth struct {
	Username string
	Token    string
}

// GitAuthor identifies the commit author for agent-generated commits.
type GitAuthor struct {
	Name  string
	Email string
}

// Git executes authenticated Git porcelain operations inside a Sandbox without
// persisting credentials to disk or repository config.
type Git struct {
	sb Sandbox
}

// NewGit constructs a Git helper bound to the given Sandbox.
func NewGit(sb Sandbox) *Git {
	if sb == nil {
		panic("sandbox: sandbox cannot be nil")
	}
	return &Git{sb: sb}
}

// Clone clones cloneURL into destDir (defaults to /workspace). When branch is
// non-empty, that branch is checked out directly.
func (g *Git) Clone(ctx context.Context, cloneURL, destDir, branch string, auth GitAuth) error {
	if strings.TrimSpace(cloneURL) == "" {
		return fmt.Errorf("%w: clone URL cannot be empty", ErrGitInvalidInput)
	}
	if strings.TrimSpace(destDir) == "" {
		destDir = defaultWorkspaceDir
	}

	args := []string{"git", "clone"}
	if b := strings.TrimSpace(branch); b != "" {
		args = append(args, "--branch", b)
	}
	args = append(args, cloneURL, destDir)

	env, err := buildGitAuthEnv(cloneURL, auth)
	if err != nil {
		return err
	}

	_, err = g.execGit(ctx, "", env, auth, args...)
	return err
}

// CreateBranch creates and checks out a new branch inside repoDir.
func (g *Git) CreateBranch(ctx context.Context, repoDir, branch string) error {
	if strings.TrimSpace(branch) == "" {
		return fmt.Errorf("%w: branch cannot be empty", ErrGitInvalidInput)
	}
	repoDir = resolveRepoDir(repoDir)

	_, err := g.execGit(ctx, repoDir, []string{"GIT_TERMINAL_PROMPT=0"}, GitAuth{}, "git", "checkout", "-b", branch)
	return err
}

// CommitAll stages all changes in repoDir and creates a commit. It returns false
// with nil error if the working tree has nothing to commit.
func (g *Git) CommitAll(ctx context.Context, repoDir, message string, author GitAuthor) (bool, error) {
	if strings.TrimSpace(message) == "" {
		return false, fmt.Errorf("%w: commit message cannot be empty", ErrGitInvalidInput)
	}
	repoDir = resolveRepoDir(repoDir)

	if _, err := g.execGit(ctx, repoDir, nil, GitAuth{}, "git", "add", "-A"); err != nil {
		return false, err
	}

	status, err := g.execGit(ctx, repoDir, nil, GitAuth{}, "git", "status", "--porcelain")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(status.Stdout) == "" {
		return false, nil
	}

	name := strings.TrimSpace(author.Name)
	if name == "" {
		name = defaultAuthorName
	}
	email := strings.TrimSpace(author.Email)
	if email == "" {
		email = defaultAuthorEmail
	}

	if _, err := g.execGit(
		ctx,
		repoDir,
		nil,
		GitAuth{},
		"git",
		"-c", "user.name="+name,
		"-c", "user.email="+email,
		"commit", "-m", message,
	); err != nil {
		return false, err
	}

	return true, nil
}

// Push pushes branch to remote (defaults to "origin") using transient HTTPS auth.
func (g *Git) Push(ctx context.Context, repoDir, remote, branch string, auth GitAuth) error {
	if strings.TrimSpace(branch) == "" {
		return fmt.Errorf("%w: branch cannot be empty", ErrGitInvalidInput)
	}
	repoDir = resolveRepoDir(repoDir)
	if strings.TrimSpace(remote) == "" {
		remote = "origin"
	}

	remoteRes, err := g.execGit(ctx, repoDir, nil, GitAuth{}, "git", "remote", "get-url", remote)
	if err != nil {
		return err
	}
	remoteURL := strings.TrimSpace(remoteRes.Stdout)

	env, err := buildGitAuthEnv(remoteURL, auth)
	if err != nil {
		return err
	}

	_, err = g.execGit(ctx, repoDir, env, auth, "git", "push", "--set-upstream", remote, branch)
	return err
}

func (g *Git) execGit(ctx context.Context, workDir string, env []string, auth GitAuth, cmd ...string) (*ExecResult, error) {
	res, err := g.sb.Exec(ctx, cmd, ExecOpts{
		WorkingDir: workDir,
		Env:        env,
	})
	if err != nil {
		return nil, fmt.Errorf("sandbox: exec %s: %s", strings.Join(cmd, " "), redactSecret(err.Error(), auth))
	}
	if res.ExitCode != 0 {
		detail := strings.TrimSpace(res.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(res.Stdout)
		}
		return res, fmt.Errorf("%w (%s, exit %d): %s", ErrGitCommand, strings.Join(cmd, " "), res.ExitCode, redactSecret(detail, auth))
	}
	return res, nil
}

func buildGitAuthEnv(rawURL string, auth GitAuth) ([]string, error) {
	env := []string{"GIT_TERMINAL_PROMPT=0"}
	if auth.Token == "" {
		return env, nil
	}

	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("%w: invalid remote URL %q", ErrGitInvalidInput, rawURL)
	}

	username := auth.Username
	if username == "" {
		username = "x-access-token"
	}

	basic := base64.StdEncoding.EncodeToString([]byte(username + ":" + auth.Token))
	headerKey := fmt.Sprintf("http.%s://%s/.extraHeader", parsed.Scheme, parsed.Host)

	env = append(env,
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0="+headerKey,
		"GIT_CONFIG_VALUE_0=Authorization: Basic "+basic,
	)
	return env, nil
}

func resolveRepoDir(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return defaultWorkspaceDir
	}
	return dir
}

func redactSecret(msg string, auth GitAuth) string {
	if auth.Token == "" {
		return msg
	}
	username := auth.Username
	if username == "" {
		username = "x-access-token"
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(username + ":" + auth.Token))
	msg = strings.ReplaceAll(msg, auth.Token, "[REDACTED]")
	msg = strings.ReplaceAll(msg, encoded, "[REDACTED]")
	return msg
}
