package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zeshhq/zesh/internal/sandbox"
)

const maxFileReadOutput = 128 * 1024 // 128KB truncation threshold

// FileRead reads file contents from the sandbox, with optional line-range filtering.
type FileRead struct{}

type fileReadArgs struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
}

func (f *FileRead) Name() string { return "file_read" }

func (f *FileRead) Description() string {
	return "Read the contents of a file inside the sandbox. Optionally specify start_line and end_line to read a specific range of lines (1-indexed, inclusive)."
}

func (f *FileRead) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Path to the file to read (relative to /workspace or absolute)",
			},
			"start_line": map[string]any{
				"type":        "integer",
				"description": "First line to include (1-indexed, optional)",
			},
			"end_line": map[string]any{
				"type":        "integer",
				"description": "Last line to include (1-indexed, inclusive, optional)",
			},
		},
		"required": []string{"path"},
	}
}

func (f *FileRead) Execute(ctx context.Context, sb sandbox.Sandbox, rawArgs json.RawMessage) (*Result, error) {
	var args fileReadArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("parse file_read args: %w", err)
	}

	if args.Path == "" {
		return &Result{Output: "path cannot be empty", IsError: true}, nil
	}

	data, err := sb.ReadFile(ctx, args.Path)
	if err != nil {
		return &Result{Output: fmt.Sprintf("failed to read %s: %s", args.Path, err), IsError: true}, nil
	}

	content := string(data)

	if args.StartLine > 0 || args.EndLine > 0 {
		content = sliceLines(content, args.StartLine, args.EndLine)
	}

	if len(content) > maxFileReadOutput {
		content = content[:maxFileReadOutput] + "\n... (file truncated; use start_line and end_line to read specific sections)"
	}

	return &Result{Output: content}, nil
}

func sliceLines(content string, start, end int) string {
	lines := strings.Split(content, "\n")
	total := len(lines)

	if start < 1 {
		start = 1
	}
	if end < 1 || end > total {
		end = total
	}
	if start > total {
		return fmt.Sprintf("(start_line %d exceeds file length of %d lines)", start, total)
	}
	if start > end {
		return fmt.Sprintf("(start_line %d > end_line %d)", start, end)
	}

	selected := lines[start-1 : end]

	var b strings.Builder
	for i, line := range selected {
		lineNum := start + i
		fmt.Fprintf(&b, "%4d | %s\n", lineNum, line)
	}
	return b.String()
}

