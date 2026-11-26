package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zeshhq/zesh/internal/sandbox"
)

// SearchCode searches for a pattern across files inside the sandbox using grep.
type SearchCode struct{}

type searchCodeArgs struct {
	Pattern     string `json:"pattern"`
	Path        string `json:"path,omitempty"`
	FilePattern string `json:"file_pattern,omitempty"`
}

func (s *SearchCode) Name() string { return "search_code" }

func (s *SearchCode) Description() string {
	return "Search for a regex or text pattern across files in the sandbox. Returns matching lines with file paths and line numbers. Use to find function definitions, error messages, imports, or any code pattern."
}

func (s *SearchCode) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Search pattern (regex or plain text)",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Directory to search in (defaults to /workspace)",
			},
			"file_pattern": map[string]any{
				"type":        "string",
				"description": "Glob filter for filenames, e.g. '*.go' or '*.py'",
			},
		},
		"required": []string{"pattern"},
	}
}

func (s *SearchCode) Execute(ctx context.Context, sb sandbox.Sandbox, rawArgs json.RawMessage) (*Result, error) {
	var args searchCodeArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("parse search_code args: %w", err)
	}

	if args.Pattern == "" {
		return &Result{Output: "pattern cannot be empty", IsError: true}, nil
	}

	dir := args.Path
	if dir == "" {
		dir = "."
	}

	cmd := fmt.Sprintf("grep -rnE --include='%s' %s %s | head -100",
		grepInclude(args.FilePattern),
		shellQuote(args.Pattern),
		dir,
	)

	execRes, err := sb.Exec(ctx, []string{"/bin/bash", "-c", cmd}, sandbox.ExecOpts{})
	if err != nil {
		return nil, fmt.Errorf("sandbox exec search_code: %w", err)
	}

	if execRes.Stdout == "" {
		return &Result{Output: fmt.Sprintf("no matches found for pattern %q", args.Pattern)}, nil
	}

	return &Result{Output: execRes.Stdout}, nil
}

func grepInclude(pattern string) string {
	if pattern == "" {
		return "*"
	}
	return pattern
}

func shellQuote(s string) string {
	return "'" + escapeShellSingleQuote(s) + "'"
}

func escapeShellSingleQuote(s string) string {
	result := ""
	for _, c := range s {
		if c == '\'' {
			result += `'\''`
		} else {
			result += string(c)
		}
	}
	return result
}

