package workflow

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/agent/provider"
	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	"github.com/zeshhq/zesh/internal/sandbox"
)

const (
	StepCreateBox     = "create_box"
	StepCheckoutCode  = "checkout_code"
	StepRunAgent      = "run_agent"
	StepVerifyChanges = "verify_changes"
	StepCreatePR      = "create_pull_request"
	StepCleanup       = "cleanup"

	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusSkipped   = "skipped"

	defaultWorkspaceDir = "/workspace"
)

// ExecutionState carries mutable runtime context shared across sequential pipeline stages.
type ExecutionState struct {
	Task      gen.Task
	Execution gen.Execution
	Sandbox   sandbox.Sandbox
	CloneAuth vcs.CloneAuth
	RepoDir   string
	Branch    string
	AgentRes  *agent.RunResult
	VerifyRes *VerifyResult
	PR        *vcs.PRDetails
}

// VerifyResult captures the outcome of running the verification command inside the sandbox.
type VerifyResult struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
}

// StepResult represents the outcome of a single pipeline action.
type StepResult struct {
	Output  any
	Skipped bool
}

// Action executes a single named stage in the workflow pipeline.
type Action interface {
	ID() string
	Run(ctx context.Context, state *ExecutionState) (*StepResult, error)
}

// AgentRunner abstracts agent execution so tests can inject deterministic doubles.
type AgentRunner interface {
	Run(ctx context.Context, req agent.RunRequest) *agent.RunResult
}

// AgentFactory resolves credentials and builds an AgentRunner per execution.
// Resolving at execution time lets credential updates take effect without restarting.
type AgentFactory interface {
	Build(ctx context.Context) (AgentRunner, error)
}

// AgentFactoryFunc adapts a function into an AgentFactory.
type AgentFactoryFunc func(ctx context.Context) (AgentRunner, error)

// Build invokes the underlying factory function.
func (f AgentFactoryFunc) Build(ctx context.Context) (AgentRunner, error) {
	return f(ctx)
}

// CredentialAgentFactory constructs an agent Engine using organization-level secrets
// from credential.Resolver, falling back to config.AgentConfig.APIKey when unset.
type CredentialAgentFactory struct {
	cfg   config.AgentConfig
	creds credential.Resolver
}

// NewCredentialAgentFactory constructs a CredentialAgentFactory with mandatory config and resolver.
func NewCredentialAgentFactory(cfg config.AgentConfig, creds credential.Resolver) *CredentialAgentFactory {
	if creds == nil {
		panic("workflow: credential resolver cannot be nil")
	}
	return &CredentialAgentFactory{
		cfg:   cfg,
		creds: creds,
	}
}

// Build resolves the LLM API key and instantiates the configured agent Engine.
func (f *CredentialAgentFactory) Build(ctx context.Context) (AgentRunner, error) {
	providerName := strings.TrimSpace(f.cfg.Provider)
	if providerName == "" {
		providerName = credential.ProviderGemini
	}

	apiKey, err := f.creds.ResolveOrgSecret(ctx, providerName)
	if err != nil {
		if !errors.Is(err, credential.ErrCredentialNotFound) {
			return nil, fmt.Errorf("resolve %s credential: %w", providerName, err)
		}
		apiKey = f.cfg.APIKey
	}

	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("no %s API key configured in credential store or environment", providerName)
	}

	var llm provider.LLMProvider
	switch providerName {
	case credential.ProviderGemini:
		opts := []provider.Option{
			provider.WithMaxRetries(2),
		}
		if f.cfg.ThinkingBudget != nil {
			opts = append(opts, provider.WithThinkingBudget(*f.cfg.ThinkingBudget))
		} else if strings.TrimSpace(f.cfg.ThinkingLevel) != "" {
			opts = append(opts, provider.WithThinkingLevel(f.cfg.ThinkingLevel))
		}
		llm = provider.NewGemini(apiKey, f.cfg.Model, opts...)
	default:
		return nil, fmt.Errorf("unsupported agent provider %q", providerName)
	}

	return agent.NewEngine(llm, tool.NewRegistry(), f.cfg), nil
}

type createBoxAction struct {
	queries   gen.Querier
	sandboxes sandbox.Manager
	cfg       config.SandboxConfig
}

func (a *createBoxAction) ID() string { return StepCreateBox }

func (a *createBoxAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	sb, err := a.sandboxes.Create(ctx, sandbox.CreateOpts{
		Image:      a.cfg.RunnerImage,
		WorkingDir: defaultWorkspaceDir,
		Timeout:    a.cfg.Timeout,
		Labels: map[string]string{
			"zesh.task_id":      state.Task.ID.String(),
			"zesh.execution_id": state.Execution.ID.String(),
			"zesh.workflow_id":  state.Execution.WorkflowID,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create sandbox: %w", err)
	}

	// Assign immediately so deferred cleanup tears down the container if Start fails.
	state.Sandbox = sb

	if err := sb.Start(ctx); err != nil {
		return nil, fmt.Errorf("start sandbox %s: %w", sb.ID(), err)
	}

	if _, err := a.queries.SetExecutionSandboxID(ctx, gen.SetExecutionSandboxIDParams{
		ID:        state.Execution.ID,
		SandboxID: textValue(sb.ID()),
	}); err != nil {
		return nil, fmt.Errorf("persist sandbox id: %w", err)
	}

	state.RepoDir = defaultWorkspaceDir

	return &StepResult{
		Output: map[string]any{
			"sandbox_id": sb.ID(),
			"image":      a.cfg.RunnerImage,
		},
	}, nil
}

type checkoutAction struct {
	vcs vcs.Provider
}

func (a *checkoutAction) ID() string { return StepCheckoutCode }

func (a *checkoutAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	auth, err := a.vcs.GetCloneAuth(ctx, state.Task.RepoFullName)
	if err != nil {
		return nil, fmt.Errorf("resolve clone auth for %s: %w", state.Task.RepoFullName, err)
	}
	state.CloneAuth = auth

	repoDir := state.RepoDir
	if repoDir == "" {
		repoDir = defaultWorkspaceDir
		state.RepoDir = repoDir
	}

	branch := buildBranchName(state.Task.ID.String(), state.Execution.ID.String())
	sbGit := sandbox.NewGit(state.Sandbox)
	gitAuth := sandbox.GitAuth{Username: auth.Username, Token: auth.Token}

	if err := sbGit.Clone(ctx, auth.CloneURL, repoDir, "", gitAuth); err != nil {
		return nil, fmt.Errorf("clone repository %s: %w", state.Task.RepoFullName, err)
	}

	if err := sbGit.CreateBranch(ctx, repoDir, branch); err != nil {
		return nil, fmt.Errorf("create branch %s: %w", branch, err)
	}
	state.Branch = branch

	return &StepResult{
		Output: map[string]any{
			"repo":      state.Task.RepoFullName,
			"branch":    branch,
			"workspace": repoDir,
		},
	}, nil
}

type runAgentAction struct {
	factory      AgentFactory
	timeout      time.Duration
	eventSink    agent.EventListener
	pipelineSink PipelineEventListener
}

func (a *runAgentAction) ID() string { return StepRunAgent }

func (a *runAgentAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	runner, err := a.factory.Build(ctx)
	if err != nil {
		return nil, fmt.Errorf("build agent runner: %w", err)
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if a.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}

	var listener agent.EventListener
	if a.eventSink != nil || a.pipelineSink != nil {
		execID := state.Execution.ID
		listener = func(ev agent.Event) {
			if a.eventSink != nil {
				a.eventSink(ev)
			}
			if a.pipelineSink != nil {
				a.pipelineSink(Event{
					ExecutionID: execID,
					Type:        string(ev.Type),
					StepID:      StepRunAgent,
					Timestamp:   ev.Timestamp,
					Data:        ev,
				})
			}
		}
	}

	objective := buildAgentObjective(state.Task)
	res := runner.Run(runCtx, agent.RunRequest{
		TaskID:        state.Task.ID.String(),
		Objective:     objective,
		Sandbox:       state.Sandbox,
		EventListener: listener,
	})
	state.AgentRes = res

	if res == nil {
		return nil, errors.New("agent returned nil result")
	}

	output := map[string]any{
		"status":       res.Status,
		"iterations":   res.Iterations,
		"duration_ms":  res.Duration.Milliseconds(),
		"final_answer": res.FinalAnswer,
		"steps":        summarizeAgentSteps(res.Steps),
	}

	if res.Status != agent.RunStatusSucceeded {
		detail := res.Error
		if detail == "" {
			detail = string(res.Status)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return &StepResult{Output: output}, fmt.Errorf("agent execution %s: %s: %w", res.Status, detail, ctxErr)
		}
		return &StepResult{Output: output}, fmt.Errorf("agent execution %s: %s", res.Status, detail)
	}

	return &StepResult{Output: output}, nil
}

type verifyAction struct {
	command string
}

func (a *verifyAction) ID() string { return StepVerifyChanges }

func (a *verifyAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	cmd := strings.TrimSpace(a.command)
	if cmd == "" {
		return &StepResult{
			Skipped: true,
			Output: map[string]any{
				"reason": "no verification command configured",
			},
		}, nil
	}

	execRes, err := state.Sandbox.Exec(ctx, []string{"sh", "-c", cmd}, sandbox.ExecOpts{
		WorkingDir: state.RepoDir,
	})
	if err != nil {
		return nil, fmt.Errorf("run verification command %q: %w", cmd, err)
	}

	verifyRes := &VerifyResult{
		Command:  cmd,
		ExitCode: execRes.ExitCode,
		Stdout:   truncateOutput(execRes.Stdout, 4096),
		Stderr:   truncateOutput(execRes.Stderr, 4096),
	}
	state.VerifyRes = verifyRes

	if execRes.ExitCode != 0 {
		detail := strings.TrimSpace(verifyRes.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(verifyRes.Stdout)
		}
		return &StepResult{Output: verifyRes}, fmt.Errorf("verification command %q exited with status %d: %s", cmd, execRes.ExitCode, detail)
	}

	return &StepResult{Output: verifyRes}, nil
}

type deliverPRAction struct {
	vcs     vcs.Provider
	draftPR bool
}

func (a *deliverPRAction) ID() string { return StepCreatePR }

func (a *deliverPRAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	sbGit := sandbox.NewGit(state.Sandbox)
	commitMsg := fmt.Sprintf("zesh: %s", strings.TrimSpace(state.Task.Title))
	if strings.TrimSpace(state.Task.Title) == "" {
		commitMsg = "zesh: automated engineering changes"
	}

	committed, err := sbGit.CommitAll(ctx, state.RepoDir, commitMsg, sandbox.GitAuthor{})
	if err != nil {
		return nil, fmt.Errorf("commit changes: %w", err)
	}

	// Refresh clone auth before pushing in case an installation token neared expiry during agent work.
	auth, err := a.vcs.GetCloneAuth(ctx, state.Task.RepoFullName)
	if err != nil {
		return nil, fmt.Errorf("resolve push auth for %s: %w", state.Task.RepoFullName, err)
	}
	state.CloneAuth = auth

	gitAuth := sandbox.GitAuth{Username: auth.Username, Token: auth.Token}
	if err := sbGit.Push(ctx, state.RepoDir, "", state.Branch, gitAuth); err != nil {
		return nil, fmt.Errorf("push branch %s: %w", state.Branch, err)
	}

	pr, err := a.vcs.CreatePullRequest(ctx, vcs.PRRequest{
		RepoFullName: state.Task.RepoFullName,
		Title:        state.Task.Title,
		Body:         buildPRBody(state),
		HeadBranch:   state.Branch,
		Draft:        a.draftPR,
		IssueNumber:  parseIssueNumber(state.Task.GithubIssueUrl.String),
	})
	if err != nil {
		return nil, fmt.Errorf("create pull request: %w", err)
	}
	state.PR = pr

	return &StepResult{
		Output: map[string]any{
			"branch":    state.Branch,
			"committed": committed,
			"pr_number": pr.Number,
			"pr_url":    pr.HTMLURL,
			"draft":     pr.Draft,
		},
	}, nil
}

type cleanupAction struct{}

func (a *cleanupAction) ID() string { return StepCleanup }

func (a *cleanupAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	if state.Sandbox == nil {
		return &StepResult{
			Skipped: true,
			Output: map[string]any{
				"reason": "no sandbox created",
			},
		}, nil
	}

	sandboxID := state.Sandbox.ID()
	if err := state.Sandbox.Stop(ctx); err != nil {
		return nil, fmt.Errorf("stop sandbox %s: %w", sandboxID, err)
	}

	return &StepResult{
		Output: map[string]any{
			"sandbox_id": sandboxID,
			"destroyed":  true,
		},
	}, nil
}

func buildBranchName(taskID, execID string) string {
	tShort := strings.ReplaceAll(taskID, "-", "")
	if len(tShort) > 8 {
		tShort = tShort[:8]
	}
	eShort := strings.ReplaceAll(execID, "-", "")
	if len(eShort) > 4 {
		eShort = eShort[:4]
	}
	return fmt.Sprintf("zesh/task-%s-%s", tShort, eShort)
}

func buildAgentObjective(task gen.Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task: %s\n", task.Title)
	if task.GithubIssueUrl.Valid && task.GithubIssueUrl.String != "" {
		fmt.Fprintf(&b, "Issue: %s\n", task.GithubIssueUrl.String)
	}
	fmt.Fprintf(&b, "Repository: %s (checked out at %s)\n\n", task.RepoFullName, defaultWorkspaceDir)
	b.WriteString(task.Prompt)
	return b.String()
}

func buildPRBody(state *ExecutionState) string {
	var b strings.Builder
	b.WriteString("## Summary\n\n")
	if state.AgentRes != nil && strings.TrimSpace(state.AgentRes.FinalAnswer) != "" {
		b.WriteString(strings.TrimSpace(state.AgentRes.FinalAnswer))
		b.WriteString("\n\n")
	} else {
		fmt.Fprintf(&b, "Automated changes for task: %s\n\n", state.Task.Title)
	}

	if state.VerifyRes != nil {
		fmt.Fprintf(&b, "## Verification\n- Command: `%s` (exit code %d)\n\n", state.VerifyRes.Command, state.VerifyRes.ExitCode)
	}

	fmt.Fprintf(&b, "_Executed by Zesh (`%s`)._", state.Execution.ID.String())
	return b.String()
}

func parseIssueNumber(rawURL string) int {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return 0
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return 0
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 2 {
		return 0
	}
	if parts[len(parts)-2] != "issues" {
		return 0
	}
	num, err := strconv.Atoi(path.Base(parsed.Path))
	if err != nil || num <= 0 {
		return 0
	}
	return num
}

func truncateOutput(s string, maxLen int) string {
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n...[truncated]"
}

func summarizeAgentSteps(steps []agent.StepRecord) []map[string]any {
	if len(steps) == 0 {
		return nil
	}

	const maxPersistedFieldLen = 1024
	out := make([]map[string]any, 0, len(steps))
	for _, s := range steps {
		durationMs := s.DurationMs
		if durationMs == 0 && s.Duration > 0 {
			durationMs = s.Duration.Milliseconds()
		}

		entry := map[string]any{
			"iteration":        s.Iteration,
			"llm_duration_ms":  s.LLMDurationMs,
			"tool_duration_ms": s.ToolDurationMs,
			"duration_ms":      durationMs,
		}
		if s.Thought != "" {
			entry["thought"] = truncateOutput(s.Thought, maxPersistedFieldLen)
		}
		if len(s.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(s.ToolCalls))
			for _, tc := range s.ToolCalls {
				call := map[string]any{
					"name":        tc.Name,
					"duration_ms": tc.DurationMs,
				}
				if tc.Args != "" {
					call["args"] = truncateOutput(tc.Args, maxPersistedFieldLen)
				}
				if tc.Output != "" {
					call["output"] = truncateOutput(tc.Output, maxPersistedFieldLen)
				}
				if tc.IsError {
					call["is_error"] = true
				}
				calls = append(calls, call)
			}
			entry["tool_calls"] = calls
		} else if s.ToolName != "" {
			entry["tool_name"] = s.ToolName
			if s.ToolArgs != "" {
				entry["tool_args"] = truncateOutput(s.ToolArgs, maxPersistedFieldLen)
			}
			if s.ToolOutput != "" {
				entry["tool_output"] = truncateOutput(s.ToolOutput, maxPersistedFieldLen)
			}
		}
		out = append(out, entry)
	}
	return out
}
