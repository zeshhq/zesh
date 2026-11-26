package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/zeshhq/zesh/internal/sandbox"
)

const maxBashOutput = 32 * 1024 // 32KB truncation threshold

// BashExec executes arbitrary shell commands inside the sandbox container.
type BashExec struct{}

type bashExecArgs struct {
	Command    string `json:"command"`
	WorkingDir string `json:"working_dir,omitempty"`
	Timeout    int    `json:"timeout_seconds,omitempty"`
}

func (b *BashExec) Name() string { return "bash_exec" }

func (b *BashExec) Description() string {
	return "Execute a shell command inside the sandbox. Returns stdout, stderr, and exit code. Use for running tests, installing dependencies, inspecting the filesystem, or any shell operation."
}

func (b *BashExec) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type":        "string",
				"description": "The shell command to execute",
			},
			"working_dir": map[string]any{
				"type":        "string",
				"description": "Working directory for execution (optional, defaults to /workspace)",
			},
			"timeout_seconds": map[string]any{
				"type":        "integer",
				"description": "Execution timeout in seconds (optional, defaults to 120)",
			},
		},
		"required": []string{"command"},
	}
}

func (b *BashExec) Execute(ctx context.Context, sb sandbox.Sandbox, rawArgs json.RawMessage) (*Result, error) {
	var args bashExecArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("parse bash_exec args: %w", err)
	}

	if args.Command == "" {
		return &Result{Output: "command cannot be empty", IsError: true}, nil
	}

	timeout := 120 * time.Second
	if args.Timeout > 0 {
		timeout = time.Duration(args.Timeout) * time.Second
	}

	execRes, err := sb.Exec(ctx, []string{"/bin/bash", "-c", args.Command}, sandbox.ExecOpts{
		WorkingDir: args.WorkingDir,
		Timeout:    timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("sandbox exec: %w", err)
	}

	output := formatExecOutput(execRes)
	return &Result{Output: output}, nil
}

func formatExecOutput(res *sandbox.ExecResult) string {
	stdout := res.Stdout
	stderr := res.Stderr

	if len(stdout) > maxBashOutput {
		stdout = stdout[:maxBashOutput] + "\n... (output truncated)"
	}
	if len(stderr) > maxBashOutput {
		stderr = stderr[:maxBashOutput] + "\n... (output truncated)"
	}

	output := fmt.Sprintf("exit_code: %d\n", res.ExitCode)
	if stdout != "" {
		output += fmt.Sprintf("stdout:\n%s\n", stdout)
	}
	if stderr != "" {
		output += fmt.Sprintf("stderr:\n%s\n", stderr)
	}

	return output
}

