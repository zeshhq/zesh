package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeshhq/zesh/internal/sandbox"
)

// FileList lists directory contents inside the sandbox with configurable depth.
type FileList struct{}

type fileListArgs struct {
	Path  string `json:"path,omitempty"`
	Depth int    `json:"depth,omitempty"`
}

func (f *FileList) Name() string { return "file_list" }

func (f *FileList) Description() string {
	return "List files and directories inside the sandbox. Returns a tree-like listing with depth control. Automatically excludes common noise directories (.git, node_modules, vendor, __pycache__)."
}

func (f *FileList) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Directory path to list (defaults to /workspace)",
			},
			"depth": map[string]any{
				"type":        "integer",
				"description": "Maximum directory depth (defaults to 3)",
			},
		},
	}
}

func (f *FileList) Execute(ctx context.Context, sb sandbox.Sandbox, rawArgs json.RawMessage) (*Result, error) {
	var args fileListArgs
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("parse file_list args: %w", err)
		}
	}

	dir := args.Path
	if dir == "" {
		dir = "."
	}

	depth := args.Depth
	if depth <= 0 {
		depth = 3
	}

	cmd := fmt.Sprintf(
		`find %s -maxdepth %d -not -path '*/.git/*' -not -path '*/node_modules/*' -not -path '*/vendor/*' -not -path '*/__pycache__/*' -not -name '.git' | head -200`,
		dir, depth,
	)

	execRes, err := sb.Exec(ctx, []string{"/bin/bash", "-c", cmd}, sandbox.ExecOpts{})
	if err != nil {
		return nil, fmt.Errorf("sandbox exec file_list: %w", err)
	}

	if execRes.ExitCode != 0 && execRes.Stderr != "" {
		return &Result{Output: fmt.Sprintf("file_list failed: %s", execRes.Stderr), IsError: true}, nil
	}

	return &Result{Output: execRes.Stdout}, nil
}

