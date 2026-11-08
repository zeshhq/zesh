package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/zeshhq/zesh/internal/config"
)

func skipIfDockerUnavailable(t *testing.T) *client.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping docker integration test in short mode")
	}

	cli, err := client.New(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		t.Skipf("skipping: cannot create docker client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err = cli.Ping(ctx, client.PingOptions{})
	if err != nil {
		t.Skipf("skipping: docker daemon unreachable: %v", err)
	}

	return cli
}

func TestDockerSandbox_Lifecycle(t *testing.T) {
	cli := skipIfDockerUnavailable(t)
	defer cli.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cfg := config.SandboxConfig{
		RunnerImage: "alpine:latest",
		Timeout:     15 * time.Second,
	}

	mgr, err := New(cfg)
	if err != nil {
		t.Fatalf("failed to create docker manager: %v", err)
	}
	defer mgr.Close()

	sb, err := mgr.Create(ctx, CreateOpts{
		Image:       "alpine:latest",
		WorkingDir:  "/workspace",
		MemoryLimit: 512 * 1024 * 1024,
	})
	if err != nil {
		t.Fatalf("failed to create sandbox: %v", err)
	}

	// Guarantee cleanup on test exit
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = sb.Stop(cleanupCtx)
	}()

	if sb.ID() == "" {
		t.Fatal("expected non-empty container ID")
	}

	// Start container
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("failed to start container: %v", err)
	}

	// Test command execution - stdout
	var liveOut bytes.Buffer
	res, err := sb.Exec(ctx, []string{"echo", "hello", "sandbox"}, ExecOpts{Stdout: &liveOut})
	if err != nil {
		t.Fatalf("exec failed: %v", err)
	}
	if res.ExitCode != 0 {
		t.Errorf("expected exit code 0, got %d", res.ExitCode)
	}
	if strings.TrimSpace(res.Stdout) != "hello sandbox" {
		t.Errorf("expected stdout %q, got %q", "hello sandbox", res.Stdout)
	}
	if strings.TrimSpace(liveOut.String()) != "hello sandbox" {
		t.Errorf("expected live stdout %q, got %q", "hello sandbox", liveOut.String())
	}

	// Test command execution - stderr
	var liveErr bytes.Buffer
	resErr, err := sb.Exec(ctx, []string{"sh", "-c", "echo sample error >&2"}, ExecOpts{Stderr: &liveErr})
	if err != nil {
		t.Fatalf("exec with stderr failed: %v", err)
	}
	if strings.TrimSpace(resErr.Stderr) != "sample error" {
		t.Errorf("expected stderr %q, got %q", "sample error", resErr.Stderr)
	}
	if strings.TrimSpace(liveErr.String()) != "sample error" {
		t.Errorf("expected live stderr %q, got %q", "sample error", liveErr.String())
	}

	// Test non-zero exit code
	resFail, err := sb.Exec(ctx, []string{"sh", "-c", "exit 42"}, ExecOpts{})
	if err != nil {
		t.Fatalf("exec failure failed: %v", err)
	}
	if resFail.ExitCode != 42 {
		t.Errorf("expected exit code 42, got %d", resFail.ExitCode)
	}

	// Test environment variables
	resEnv, err := sb.Exec(ctx, []string{"sh", "-c", "echo $TEST_VAR"}, ExecOpts{
		Env: []string{"TEST_VAR=isolated_value"},
	})
	if err != nil {
		t.Fatalf("exec env failed: %v", err)
	}
	if strings.TrimSpace(resEnv.Stdout) != "isolated_value" {
		t.Errorf("expected env stdout %q, got %q", "isolated_value", resEnv.Stdout)
	}

	// Test file write and read
	filePath := "/workspace/nested/test.txt"
	fileData := []byte("hello from inside docker sandbox")
	if err := sb.WriteFile(ctx, filePath, fileData); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	readData, err := sb.ReadFile(ctx, filePath)
	if err != nil {
		t.Fatalf("read file failed: %v", err)
	}
	if !bytes.Equal(readData, fileData) {
		t.Errorf("expected file data %q, got %q", string(fileData), string(readData))
	}

	// Test artifact extraction
	artifact1 := "/workspace/artifacts/output.json"
	artifact2 := "/workspace/artifacts/diff.patch"
	if err := sb.WriteFile(ctx, artifact1, []byte(`{"status":"ok"}`)); err != nil {
		t.Fatalf("write artifact 1 failed: %v", err)
	}
	if err := sb.WriteFile(ctx, artifact2, []byte("--- a\n+++ b\n")); err != nil {
		t.Fatalf("write artifact 2 failed: %v", err)
	}

	artifacts, err := sb.CopyArtifacts(ctx, []string{"*.json", "*.patch"})
	if err != nil {
		t.Fatalf("copy artifacts failed: %v", err)
	}
	if len(artifacts) < 2 {
		t.Errorf("expected at least 2 artifacts, got %d (%+v)", len(artifacts), artifacts)
	}

	// Test stop and cleanup
	if err := sb.Stop(ctx); err != nil {
		t.Fatalf("stop sandbox failed: %v", err)
	}

	// Verify container is removed from host
	inspectCtx, inspectCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer inspectCancel()
	_, err = cli.ContainerInspect(inspectCtx, sb.ID(), client.ContainerInspectOptions{})
	if err == nil {
		t.Errorf("expected error inspecting removed container, got nil")
	}
}

func TestDockerSandbox_ContextTimeoutTeardown(t *testing.T) {
	cli := skipIfDockerUnavailable(t)
	defer cli.Close()

	ctx := context.Background()

	cfg := config.SandboxConfig{
		RunnerImage: "alpine:latest",
		Timeout:     5 * time.Second,
	}

	mgr, err := New(cfg)
	if err != nil {
		t.Fatalf("failed to create docker manager: %v", err)
	}
	defer mgr.Close()

	sb, err := mgr.Create(ctx, CreateOpts{
		Image: "alpine:latest",
	})
	if err != nil {
		t.Fatalf("failed to create sandbox: %v", err)
	}

	if err := sb.Start(ctx); err != nil {
		t.Fatalf("failed to start sandbox: %v", err)
	}

	containerID := sb.ID()

	// Run command with very short timeout context
	timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer timeoutCancel()

	_, err = sb.Exec(timeoutCtx, []string{"sleep", "10"}, ExecOpts{})
	if err == nil {
		t.Error("expected timeout error, got nil")
	}

	// Always teardown sandbox
	stopCtx, stopCancel := context.WithTimeout(ctx, 5*time.Second)
	defer stopCancel()
	if err := sb.Stop(stopCtx); err != nil {
		t.Fatalf("stop failed: %v", err)
	}

	// Verify container cleanup
	_, err = cli.ContainerInspect(stopCtx, containerID, client.ContainerInspectOptions{})
	if err == nil {
		t.Errorf("expected container %s to be destroyed, but it still exists", containerID)
	}
}

