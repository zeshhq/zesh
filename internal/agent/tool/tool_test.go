package tool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/zeshhq/zesh/internal/agent/tool"
	"github.com/zeshhq/zesh/internal/sandbox"
)

func setupSandbox(t *testing.T, files map[string]string) *sandbox.MockSandbox {
	t.Helper()
	sb := sandbox.NewMockSandbox("test-sandbox")
	if err := sb.Start(context.Background()); err != nil {
		t.Fatalf("start sandbox: %v", err)
	}
	for path, content := range files {
		if err := sb.WriteFile(context.Background(), path, []byte(content)); err != nil {
			t.Fatalf("write file %s: %v", path, err)
		}
	}
	return sb
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return data
}

func TestFileRead_FullFile(t *testing.T) {
	sb := setupSandbox(t, map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})

	fr := &tool.FileRead{}
	result, err := fr.Execute(context.Background(), sb, mustJSON(t, map[string]string{"path": "main.go"}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Output)
	}
	if !strings.Contains(result.Output, "package main") {
		t.Errorf("expected 'package main' in output, got: %s", result.Output)
	}
}

func TestFileRead_LineRange(t *testing.T) {
	content := "line1\nline2\nline3\nline4\nline5\n"
	sb := setupSandbox(t, map[string]string{"test.txt": content})

	fr := &tool.FileRead{}
	result, err := fr.Execute(context.Background(), sb, mustJSON(t, map[string]any{
		"path":       "test.txt",
		"start_line": 2,
		"end_line":   4,
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.Output, "line2") || !strings.Contains(result.Output, "line4") {
		t.Errorf("expected lines 2-4, got: %s", result.Output)
	}
	if strings.Contains(result.Output, "line1") || strings.Contains(result.Output, "line5") {
		t.Errorf("output should not contain lines outside range: %s", result.Output)
	}
}

func TestFileRead_NotFound(t *testing.T) {
	sb := setupSandbox(t, nil)

	fr := &tool.FileRead{}
	result, err := fr.Execute(context.Background(), sb, mustJSON(t, map[string]string{"path": "nonexistent.go"}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for missing file")
	}
}

func TestFileRead_EmptyPath(t *testing.T) {
	sb := setupSandbox(t, nil)

	fr := &tool.FileRead{}
	result, err := fr.Execute(context.Background(), sb, mustJSON(t, map[string]string{"path": ""}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for empty path")
	}
}

func TestFileEdit_SuccessfulReplace(t *testing.T) {
	original := "func Add(a, b int) int {\n\treturn a - b\n}\n"
	sb := setupSandbox(t, map[string]string{"math.go": original})

	fe := &tool.FileEdit{}
	result, err := fe.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"path":        "math.go",
		"old_content": "return a - b",
		"new_content": "return a + b",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Output)
	}

	data, _ := sb.ReadFile(context.Background(), "math.go")
	if !strings.Contains(string(data), "return a + b") {
		t.Errorf("expected edited content, got: %s", string(data))
	}
}

func TestFileEdit_NoMatch(t *testing.T) {
	sb := setupSandbox(t, map[string]string{"test.go": "package test\n"})

	fe := &tool.FileEdit{}
	result, err := fe.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"path":        "test.go",
		"old_content": "does not exist",
		"new_content": "replacement",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for no match")
	}
	if !strings.Contains(result.Output, "not found") {
		t.Errorf("expected 'not found' message, got: %s", result.Output)
	}
}

func TestFileEdit_AmbiguousMatch(t *testing.T) {
	sb := setupSandbox(t, map[string]string{
		"dup.go": "foo\nfoo\nbar\n",
	})

	fe := &tool.FileEdit{}
	result, err := fe.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"path":        "dup.go",
		"old_content": "foo",
		"new_content": "baz",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for ambiguous match")
	}
	if !strings.Contains(result.Output, "2 locations") {
		t.Errorf("expected '2 locations' message, got: %s", result.Output)
	}
}

func TestFileEdit_CreateNew(t *testing.T) {
	sb := setupSandbox(t, nil)

	fe := &tool.FileEdit{}
	result, err := fe.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"path":        "new_file.txt",
		"old_content": "",
		"new_content": "hello world\n",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Output)
	}

	data, err := sb.ReadFile(context.Background(), "new_file.txt")
	if err != nil {
		t.Fatalf("read created file: %v", err)
	}
	if string(data) != "hello world\n" {
		t.Errorf("expected 'hello world\\n', got: %q", string(data))
	}
}

func TestBashExec_Success(t *testing.T) {
	sb := setupSandbox(t, nil)
	sb.SetOnExec(func(ctx context.Context, cmd []string, opts sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		return &sandbox.ExecResult{
			ExitCode: 0,
			Stdout:   "PASS\n",
		}, nil
	})

	be := &tool.BashExec{}
	result, err := be.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"command": "go test ./...",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Output)
	}
	if !strings.Contains(result.Output, "exit_code: 0") {
		t.Errorf("expected exit_code: 0, got: %s", result.Output)
	}
	if !strings.Contains(result.Output, "PASS") {
		t.Errorf("expected PASS in output, got: %s", result.Output)
	}
}

func TestBashExec_Failure(t *testing.T) {
	sb := setupSandbox(t, nil)
	sb.SetOnExec(func(ctx context.Context, cmd []string, opts sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		return &sandbox.ExecResult{
			ExitCode: 1,
			Stderr:   "compilation error\n",
		}, nil
	})

	be := &tool.BashExec{}
	result, err := be.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"command": "go build .",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.Output, "exit_code: 1") {
		t.Errorf("expected exit_code: 1, got: %s", result.Output)
	}
}

func TestBashExec_EmptyCommand(t *testing.T) {
	sb := setupSandbox(t, nil)

	be := &tool.BashExec{}
	result, err := be.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"command": "",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for empty command")
	}
}

func TestSearchCode_EmptyPattern(t *testing.T) {
	sb := setupSandbox(t, nil)

	sc := &tool.SearchCode{}
	result, err := sc.Execute(context.Background(), sb, mustJSON(t, map[string]string{"pattern": ""}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for empty pattern")
	}
}

func TestSearchCode_Success(t *testing.T) {
	sb := setupSandbox(t, nil)
	sb.SetOnExec(func(ctx context.Context, cmd []string, opts sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		return &sandbox.ExecResult{
			ExitCode: 0,
			Stdout:   "main.go:10:func Target() {}\n",
		}, nil
	})

	sc := &tool.SearchCode{}
	result, err := sc.Execute(context.Background(), sb, mustJSON(t, map[string]string{
		"pattern": "Target",
		"path":    ".",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Output)
	}
	if !strings.Contains(result.Output, "main.go:10:func Target") {
		t.Errorf("expected grep output, got: %s", result.Output)
	}
}

func TestFileList_Success(t *testing.T) {
	sb := setupSandbox(t, nil)
	sb.SetOnExec(func(ctx context.Context, cmd []string, opts sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		return &sandbox.ExecResult{
			ExitCode: 0,
			Stdout:   "./main.go\n./pkg/util.go\n",
		}, nil
	})

	fl := &tool.FileList{}
	result, err := fl.Execute(context.Background(), sb, mustJSON(t, map[string]any{
		"path":  ".",
		"depth": 2,
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Output)
	}
	if !strings.Contains(result.Output, "main.go") {
		t.Errorf("expected file_list output, got: %s", result.Output)
	}
}

func TestRegistry_UnknownTool(t *testing.T) {
	sb := setupSandbox(t, nil)
	reg := tool.NewRegistry()

	result := reg.Execute(context.Background(), sb, "nonexistent_tool", json.RawMessage(`{}`))
	if !result.IsError {
		t.Error("expected IsError=true for unknown tool")
	}
	if !strings.Contains(result.Output, "unknown tool") {
		t.Errorf("expected 'unknown tool' message, got: %s", result.Output)
	}
}

func TestRegistry_HasAllTools(t *testing.T) {
	reg := tool.NewRegistry()
	defs := reg.Definitions()

	expected := map[string]bool{
		"bash_exec":   false,
		"file_read":   false,
		"file_edit":   false,
		"file_list":   false,
		"search_code": false,
	}

	for _, d := range defs {
		if _, ok := expected[d.Name]; ok {
			expected[d.Name] = true
		}
	}

	for name, found := range expected {
		if !found {
			t.Errorf("tool %q not found in registry", name)
		}
	}
}

func TestFileRead_TruncatesLargeOutput(t *testing.T) {
	largeContent := strings.Repeat("a", 150*1024)
	sb := setupSandbox(t, map[string]string{
		"large.txt": largeContent,
	})

	fr := &tool.FileRead{}
	result, err := fr.Execute(context.Background(), sb, mustJSON(t, map[string]string{"path": "large.txt"}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected tool error: %s", result.Output)
	}
	if !strings.Contains(result.Output, "file truncated") {
		t.Errorf("expected truncation notice, got output of length %d", len(result.Output))
	}
	if len(result.Output) >= len(largeContent) {
		t.Errorf("expected output shorter than %d, got %d", len(largeContent), len(result.Output))
	}
}

