package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/sandbox"
)

const defaultPlaywrightCommand = "npx playwright test --reporter=json"

var playwrightConfigFiles = []string{
	"playwright.config.ts",
	"playwright.config.js",
	"playwright.config.mjs",
	"playwright.config.cjs",
}

var playwrightArtifactPatterns = []string{
	"*.png",
	"*.jpg",
	"*.jpeg",
	"*.webm",
	"*trace.zip",
	"playwright-report.json",
}

// PersistedArtifact summarizes an artifact stored on disk and indexed in PostgreSQL.
type PersistedArtifact struct {
	ID        uuid.UUID `json:"id"`
	Type      string    `json:"type"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	SizeBytes int64     `json:"size_bytes"`
	MimeType  string    `json:"mime_type,omitempty"`
}

// VerifyResult captures the outcome of running configured verification commands
// and/or auto-detected Playwright browser tests inside the sandbox.
type VerifyResult struct {
	Command            string              `json:"command,omitempty"`
	ExitCode           int                 `json:"exit_code"`
	Stdout             string              `json:"stdout,omitempty"`
	Stderr             string              `json:"stderr,omitempty"`
	PlaywrightDetected bool                `json:"playwright_detected,omitempty"`
	PlaywrightCommand  string              `json:"playwright_command,omitempty"`
	PlaywrightExitCode *int                `json:"playwright_exit_code,omitempty"`
	Artifacts          []PersistedArtifact `json:"artifacts,omitempty"`
}

type verifyAction struct {
	queries   gen.Querier
	artifacts artifact.Store
	cfg       config.WorkflowConfig
}

func (a *verifyAction) ID() string { return StepVerifyChanges }

func (a *verifyAction) Run(ctx context.Context, state *ExecutionState) (*StepResult, error) {
	cmd := strings.TrimSpace(a.cfg.VerifyCommand)
	pwDetected := a.cfg.PlaywrightEnabled && detectPlaywrightSuite(ctx, state.Sandbox, state.RepoDir)

	if cmd == "" && !pwDetected {
		return &StepResult{
			Skipped: true,
			Output: map[string]any{
				"reason": "no verification command configured and no Playwright suite detected",
			},
		}, nil
	}

	verifyRes := &VerifyResult{
		PlaywrightDetected: pwDetected,
	}
	state.VerifyRes = verifyRes

	if cmd != "" {
		execRes, err := state.Sandbox.Exec(ctx, []string{"sh", "-c", cmd}, sandbox.ExecOpts{
			WorkingDir: state.RepoDir,
		})
		if err != nil {
			return nil, fmt.Errorf("run verification command %q: %w", cmd, err)
		}

		verifyRes.Command = cmd
		verifyRes.ExitCode = execRes.ExitCode
		verifyRes.Stdout = truncateOutput(execRes.Stdout, 4096)
		verifyRes.Stderr = truncateOutput(execRes.Stderr, 4096)

		if combined := formatCommandLog(cmd, execRes); len(combined) > 0 {
			if saved, saveErr := a.persistArtifact(ctx, state, "verify.log", combined, artifact.TypeLog, "text/plain"); saveErr == nil {
				verifyRes.Artifacts = append(verifyRes.Artifacts, saved)
			}
		}

		if execRes.ExitCode != 0 {
			detail := strings.TrimSpace(verifyRes.Stderr)
			if detail == "" {
				detail = strings.TrimSpace(verifyRes.Stdout)
			}
			return &StepResult{Output: verifyRes}, fmt.Errorf("verification command %q exited with status %d: %s", cmd, execRes.ExitCode, detail)
		}
	}

	if pwDetected {
		pwCmd := strings.TrimSpace(a.cfg.PlaywrightCommand)
		if pwCmd == "" {
			pwCmd = defaultPlaywrightCommand
		}
		verifyRes.PlaywrightCommand = pwCmd

		pwExec, err := state.Sandbox.Exec(ctx, []string{"sh", "-c", pwCmd}, sandbox.ExecOpts{
			WorkingDir: state.RepoDir,
		})
		if err != nil {
			return &StepResult{Output: verifyRes}, fmt.Errorf("run playwright verification %q: %w", pwCmd, err)
		}

		exitCode := pwExec.ExitCode
		verifyRes.PlaywrightExitCode = &exitCode
		if verifyRes.Command == "" {
			verifyRes.Command = pwCmd
			verifyRes.ExitCode = exitCode
			verifyRes.Stdout = truncateOutput(pwExec.Stdout, 4096)
			verifyRes.Stderr = truncateOutput(pwExec.Stderr, 4096)
		}

		extracted := a.collectPlaywrightArtifacts(ctx, state, pwExec)
		verifyRes.Artifacts = append(verifyRes.Artifacts, extracted...)

		if pwExec.ExitCode != 0 {
			detail := strings.TrimSpace(pwExec.Stderr)
			if detail == "" {
				detail = strings.TrimSpace(truncateOutput(pwExec.Stdout, 1024))
			}
			return &StepResult{Output: verifyRes}, fmt.Errorf("playwright verification exited with status %d: %s", pwExec.ExitCode, detail)
		}
	}

	return &StepResult{Output: verifyRes}, nil
}

func (a *verifyAction) collectPlaywrightArtifacts(ctx context.Context, state *ExecutionState, pwExec *sandbox.ExecResult) []PersistedArtifact {
	var saved []PersistedArtifact
	seenReport := false

	files, err := state.Sandbox.CopyArtifacts(ctx, playwrightArtifactPatterns)
	if err != nil {
		slog.Warn("failed to copy playwright artifacts from sandbox",
			"execution_id", state.Execution.ID,
			"error", err,
		)
	} else {
		for _, f := range files {
			if len(f.Data) == 0 {
				continue
			}
			relName := normalizeSandboxArtifactName(f.Path, state.RepoDir)
			if relName == "playwright-report.json" {
				seenReport = true
			}
			artType, mimeType := artifact.DetectTypeAndMIME(relName, f.Data)
			if persisted, persistErr := a.persistArtifact(ctx, state, relName, f.Data, artType, mimeType); persistErr == nil {
				saved = append(saved, persisted)
			} else {
				slog.Warn("failed to persist sandbox artifact",
					"execution_id", state.Execution.ID,
					"artifact", relName,
					"error", persistErr,
				)
			}
		}
	}

	trimmedStdout := strings.TrimSpace(pwExec.Stdout)
	if !seenReport && trimmedStdout != "" {
		if strings.HasPrefix(trimmedStdout, "{") && json.Valid([]byte(trimmedStdout)) {
			if persisted, persistErr := a.persistArtifact(ctx, state, "playwright-report.json", []byte(trimmedStdout), artifact.TypeTestReport, "application/json"); persistErr == nil {
				saved = append(saved, persisted)
			}
		} else {
			if persisted, persistErr := a.persistArtifact(ctx, state, "playwright-stdout.log", []byte(pwExec.Stdout), artifact.TypeLog, "text/plain"); persistErr == nil {
				saved = append(saved, persisted)
			}
		}
	}

	if strings.TrimSpace(pwExec.Stderr) != "" {
		if persisted, persistErr := a.persistArtifact(ctx, state, "playwright-stderr.log", []byte(pwExec.Stderr), artifact.TypeLog, "text/plain"); persistErr == nil {
			saved = append(saved, persisted)
		}
	}

	return saved
}

func (a *verifyAction) persistArtifact(
	ctx context.Context,
	state *ExecutionState,
	name string,
	data []byte,
	artType string,
	mimeType string,
) (PersistedArtifact, error) {
	storedPath, err := a.artifacts.Save(ctx, state.Execution.ID.String(), name, data)
	if err != nil {
		return PersistedArtifact{}, err
	}

	var stepID *uuid.UUID
	if state.CurrentStepID != uuid.Nil {
		id := state.CurrentStepID
		stepID = &id
	}

	rec, err := a.queries.CreateArtifact(ctx, gen.CreateArtifactParams{
		ExecutionID: state.Execution.ID,
		StepID:      stepID,
		Type:        artType,
		Name:        name,
		Path:        storedPath,
		SizeBytes:   int64(len(data)),
		MimeType:    textValue(mimeType),
	})
	if err != nil {
		return PersistedArtifact{}, err
	}

	state.Artifacts = append(state.Artifacts, rec)
	return PersistedArtifact{
		ID:        rec.ID,
		Type:      rec.Type,
		Name:      rec.Name,
		Path:      rec.Path,
		SizeBytes: rec.SizeBytes,
		MimeType:  mimeType,
	}, nil
}

func detectPlaywrightSuite(ctx context.Context, sb sandbox.Sandbox, repoDir string) bool {
	for _, cfgFile := range playwrightConfigFiles {
		if sandboxFileExists(ctx, sb, repoDir, cfgFile) {
			return true
		}
	}

	pkgBytes, ok := readSandboxFile(ctx, sb, repoDir, "package.json")
	if !ok {
		return false
	}

	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(pkgBytes, &pkg); err != nil {
		return false
	}

	if _, ok := pkg.DevDependencies["@playwright/test"]; ok {
		return true
	}
	if _, ok := pkg.Dependencies["@playwright/test"]; ok {
		return true
	}
	return false
}

func sandboxFileExists(ctx context.Context, sb sandbox.Sandbox, repoDir, name string) bool {
	_, ok := readSandboxFile(ctx, sb, repoDir, name)
	return ok
}

func readSandboxFile(ctx context.Context, sb sandbox.Sandbox, repoDir, name string) ([]byte, bool) {
	candidates := []string{name}
	if repoDir != "" {
		candidates = append([]string{path.Join(repoDir, name)}, candidates...)
	}
	for _, candidate := range candidates {
		data, err := sb.ReadFile(ctx, candidate)
		if err == nil {
			return data, true
		}
	}
	return nil, false
}

func normalizeSandboxArtifactName(rawPath, repoDir string) string {
	cleaned := strings.TrimSpace(rawPath)
	if repoDir != "" {
		prefix := strings.TrimSuffix(repoDir, "/") + "/"
		cleaned = strings.TrimPrefix(cleaned, prefix)
	}
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" {
		return "artifact.bin"
	}
	return cleaned
}

func formatCommandLog(cmd string, res *sandbox.ExecResult) []byte {
	if strings.TrimSpace(res.Stdout) == "" && strings.TrimSpace(res.Stderr) == "" {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\nexit_code: %d\n", cmd, res.ExitCode)
	if res.Stdout != "" {
		b.WriteString("\n--- stdout ---\n")
		b.WriteString(res.Stdout)
	}
	if res.Stderr != "" {
		b.WriteString("\n--- stderr ---\n")
		b.WriteString(res.Stderr)
	}
	return []byte(b.String())
}
