package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zeshhq/zesh/internal/sandbox"
)

// FileEdit applies an exact string replacement within a file in the sandbox.
// The old_content must match exactly once within the file; zero or multiple
// matches produce a descriptive error so the model can self-correct.
type FileEdit struct{}

type fileEditArgs struct {
	Path       string `json:"path"`
	OldContent string `json:"old_content"`
	NewContent string `json:"new_content"`
}

func (f *FileEdit) Name() string { return "file_edit" }

func (f *FileEdit) Description() string {
	return "Apply an exact string replacement to a file. old_content must match exactly once in the file. Provide enough surrounding context in old_content to ensure a unique match. new_content replaces old_content entirely. To create a new file, set old_content to empty string."
}

func (f *FileEdit) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Path to the file to edit (relative to /workspace or absolute)",
			},
			"old_content": map[string]any{
				"type":        "string",
				"description": "Exact string to find and replace. Must match exactly once. Empty string creates a new file.",
			},
			"new_content": map[string]any{
				"type":        "string",
				"description": "Replacement content",
			},
		},
		"required": []string{"path", "old_content", "new_content"},
	}
}

func (f *FileEdit) Execute(ctx context.Context, sb sandbox.Sandbox, rawArgs json.RawMessage) (*Result, error) {
	var args fileEditArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("parse file_edit args: %w", err)
	}

	if args.Path == "" {
		return &Result{Output: "path cannot be empty", IsError: true}, nil
	}

	// Creating a new file when old_content is empty.
	if args.OldContent == "" {
		if err := sb.WriteFile(ctx, args.Path, []byte(args.NewContent)); err != nil {
			return &Result{Output: fmt.Sprintf("failed to create %s: %s", args.Path, err), IsError: true}, nil
		}
		return &Result{Output: fmt.Sprintf("created %s (%d bytes)", args.Path, len(args.NewContent))}, nil
	}

	data, err := sb.ReadFile(ctx, args.Path)
	if err != nil {
		return &Result{Output: fmt.Sprintf("failed to read %s: %s", args.Path, err), IsError: true}, nil
	}

	content := string(data)
	count := strings.Count(content, args.OldContent)

	if count == 0 {
		return &Result{
			Output:  fmt.Sprintf("old_content not found in %s. Verify the exact text including whitespace and indentation.", args.Path),
			IsError: true,
		}, nil
	}
	if count > 1 {
		return &Result{
			Output:  fmt.Sprintf("old_content matches %d locations in %s. Include more surrounding context to make the match unique.", count, args.Path),
			IsError: true,
		}, nil
	}

	updated := strings.Replace(content, args.OldContent, args.NewContent, 1)

	if err := sb.WriteFile(ctx, args.Path, []byte(updated)); err != nil {
		return &Result{Output: fmt.Sprintf("failed to write %s: %s", args.Path, err), IsError: true}, nil
	}

	return &Result{Output: fmt.Sprintf("edited %s successfully", args.Path)}, nil
}

