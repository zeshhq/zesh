package sandbox

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestMockSandbox(t *testing.T) {
	ctx := context.Background()
	mgr := NewMockManager()

	sb, err := mgr.Create(ctx, CreateOpts{})
	if err != nil {
		t.Fatalf("failed to create sandbox: %v", err)
	}

	// Operations before Start should fail.
	if err := sb.WriteFile(ctx, "/test.txt", []byte("data")); !errors.Is(err, ErrSandboxNotStarted) {
		t.Errorf("expected ErrSandboxNotStarted, got %v", err)
	}
	if _, err := sb.ReadFile(ctx, "/test.txt"); !errors.Is(err, ErrSandboxNotStarted) {
		t.Errorf("expected ErrSandboxNotStarted, got %v", err)
	}
	if _, err := sb.Exec(ctx, []string{"echo", "hi"}, ExecOpts{}); !errors.Is(err, ErrSandboxNotStarted) {
		t.Errorf("expected ErrSandboxNotStarted, got %v", err)
	}

	// Start sandbox.
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("start failed: %v", err)
	}

	// Test WriteFile and ReadFile.
	content := []byte("hello from mock")
	if err := sb.WriteFile(ctx, "/workspace/hello.txt", content); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	read, err := sb.ReadFile(ctx, "/workspace/hello.txt")
	if err != nil {
		t.Fatalf("read file failed: %v", err)
	}
	if !bytes.Equal(read, content) {
		t.Errorf("content mismatch, expected %q, got %q", string(content), string(read))
	}

	// Test Exec.
	var stdout bytes.Buffer
	res, err := sb.Exec(ctx, []string{"echo", "hello", "world"}, ExecOpts{Stdout: &stdout})
	if err != nil {
		t.Fatalf("exec failed: %v", err)
	}
	if res.ExitCode != 0 {
		t.Errorf("expected exit code 0, got %d", res.ExitCode)
	}
	if res.Stdout != "hello world\n" {
		t.Errorf("expected %q, got %q", "hello world\n", res.Stdout)
	}
	if stdout.String() != "hello world\n" {
		t.Errorf("expected live stdout %q, got %q", "hello world\n", stdout.String())
	}

	// Test CopyArtifacts.
	artifacts, err := sb.CopyArtifacts(ctx, []string{"*.txt"})
	if err != nil {
		t.Fatalf("copy artifacts failed: %v", err)
	}
	if len(artifacts) != 1 || artifacts[0].Path != "/workspace/hello.txt" {
		t.Errorf("expected 1 artifact, got %+v", artifacts)
	}

	// Stop sandbox.
	if err := sb.Stop(ctx); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if err := sb.WriteFile(ctx, "/test2.txt", []byte("data")); !errors.Is(err, ErrSandboxStopped) {
		t.Errorf("expected ErrSandboxStopped, got %v", err)
	}
}

