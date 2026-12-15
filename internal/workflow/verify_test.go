package workflow

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/sandbox"
)

func TestVerifyAction_PlaywrightAutoDetectAndArtifacts(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	sb := sandbox.NewMockSandbox("pw-box")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("sb.Start() error = %v", err)
	}
	if err := sb.WriteFile(ctx, "/workspace/playwright.config.ts", []byte("export default {};")); err != nil {
		t.Fatalf("WriteFile(playwright.config.ts) error = %v", err)
	}

	pngBytes := []byte("\x89PNG\r\n\x1a\nverified-screenshot")
	reportJSON := `{"stats":{"expected":2,"unexpected":0}}`

	sb.SetOnExec(func(execCtx context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		joined := strings.Join(cmd, " ")
		if strings.Contains(joined, "npx playwright test") {
			_ = sb.WriteFile(execCtx, "/workspace/test-results/home/screenshot.png", pngBytes)
			return &sandbox.ExecResult{
				ExitCode: 0,
				Stdout:   reportJSON,
			}, nil
		}
		return &sandbox.ExecResult{ExitCode: 0}, nil
	})

	stepID := uuid.New()
	state := &ExecutionState{
		Task:          h.task,
		Execution:     h.execution,
		CurrentStepID: stepID,
		Sandbox:       sb,
		RepoDir:       "/workspace",
	}

	action := &verifyAction{
		queries:   h.queries,
		artifacts: h.artStore,
		cfg: config.WorkflowConfig{
			PlaywrightEnabled: true,
			PlaywrightCommand: defaultPlaywrightCommand,
		},
	}

	res, err := action.Run(ctx, state)
	if err != nil {
		t.Fatalf("verifyAction.Run() error = %v", err)
	}
	if res.Skipped {
		t.Fatalf("expected Playwright verification not to be skipped")
	}

	verifyRes, ok := res.Output.(*VerifyResult)
	if !ok {
		t.Fatalf("expected *VerifyResult output, got %T", res.Output)
	}
	if !verifyRes.PlaywrightDetected {
		t.Fatalf("expected PlaywrightDetected = true")
	}
	if verifyRes.PlaywrightExitCode == nil || *verifyRes.PlaywrightExitCode != 0 {
		t.Fatalf("expected PlaywrightExitCode = 0, got %v", verifyRes.PlaywrightExitCode)
	}
	if len(h.artifacts) != 2 {
		t.Fatalf("expected 2 persisted DB artifacts (screenshot + json report), got %d", len(h.artifacts))
	}

	var foundScreenshot, foundReport bool
	for _, rec := range h.artifacts {
		if rec.StepID == nil || *rec.StepID != stepID {
			t.Fatalf("expected artifact step_id %s, got %v", stepID, rec.StepID)
		}
		data, getErr := h.artStore.Get(ctx, rec.Path)
		if getErr != nil {
			t.Fatalf("artStore.Get(%q) error = %v", rec.Path, getErr)
		}
		switch rec.Type {
		case artifact.TypeScreenshot:
			foundScreenshot = true
			if !bytes.Equal(data, pngBytes) {
				t.Fatalf("screenshot content mismatch")
			}
		case artifact.TypeTestReport:
			foundReport = true
			if string(data) != reportJSON {
				t.Fatalf("report content mismatch: got %q", string(data))
			}
		}
	}
	if !foundScreenshot || !foundReport {
		t.Fatalf("expected both screenshot (%v) and report (%v) artifacts", foundScreenshot, foundReport)
	}
}

func TestVerifyAction_PlaywrightFailureStillPersistsScreenshots(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	sb := sandbox.NewMockSandbox("pw-fail-box")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("sb.Start() error = %v", err)
	}
	if err := sb.WriteFile(ctx, "/workspace/package.json", []byte(`{"devDependencies":{"@playwright/test":"^1.50.0"}}`)); err != nil {
		t.Fatalf("WriteFile(package.json) error = %v", err)
	}

	failShot := []byte("\x89PNG\r\n\x1a\nfailure-screenshot")
	sb.SetOnExec(func(execCtx context.Context, cmd []string, _ sandbox.ExecOpts) (*sandbox.ExecResult, error) {
		if strings.Contains(strings.Join(cmd, " "), "npx playwright test") {
			_ = sb.WriteFile(execCtx, "/workspace/test-results/failed/failure.png", failShot)
			return &sandbox.ExecResult{
				ExitCode: 1,
				Stderr:   "1 failed: login.spec.ts",
			}, nil
		}
		return &sandbox.ExecResult{ExitCode: 0}, nil
	})

	state := &ExecutionState{
		Task:      h.task,
		Execution: h.execution,
		Sandbox:   sb,
		RepoDir:   "/workspace",
	}

	action := &verifyAction{
		queries:   h.queries,
		artifacts: h.artStore,
		cfg: config.WorkflowConfig{
			PlaywrightEnabled: true,
		},
	}

	res, err := action.Run(ctx, state)
	if err == nil {
		t.Fatalf("expected error on Playwright test failure")
	}
	if res == nil || res.Output == nil {
		t.Fatalf("expected VerifyResult output even on failure")
	}

	var savedShot *gen.Artifact
	for i := range h.artifacts {
		if h.artifacts[i].Type == artifact.TypeScreenshot {
			savedShot = &h.artifacts[i]
		}
	}
	if savedShot == nil {
		t.Fatalf("expected failure screenshot to be persisted, got %+v", h.artifacts)
	}
}

func TestVerifyAction_SkipsWhenNoCommandAndNoPlaywright(t *testing.T) {
	ctx := context.Background()
	h := newPipelineHarness(t)

	sb := sandbox.NewMockSandbox("plain-box")
	if err := sb.Start(ctx); err != nil {
		t.Fatalf("sb.Start() error = %v", err)
	}

	state := &ExecutionState{
		Task:      h.task,
		Execution: h.execution,
		Sandbox:   sb,
		RepoDir:   "/workspace",
	}

	action := &verifyAction{
		queries:   h.queries,
		artifacts: h.artStore,
		cfg: config.WorkflowConfig{
			PlaywrightEnabled: true,
		},
	}

	res, err := action.Run(ctx, state)
	if err != nil {
		t.Fatalf("verifyAction.Run() error = %v", err)
	}
	if !res.Skipped {
		t.Fatalf("expected verifyAction to skip when no command and no Playwright suite")
	}
}
