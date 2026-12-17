package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zeshhq/zesh/internal/agent"
	"github.com/zeshhq/zesh/internal/artifact"
	"github.com/zeshhq/zesh/internal/config"
	"github.com/zeshhq/zesh/internal/db/gen"
	"github.com/zeshhq/zesh/internal/integration/vcs"
	"github.com/zeshhq/zesh/internal/sandbox"
)

// Event represents a lifecycle or agent event emitted during pipeline execution.
type Event struct {
	ExecutionID uuid.UUID `json:"execution_id"`
	Type        string    `json:"type"`
	StepID      string    `json:"step_id,omitempty"`
	Status      string    `json:"status,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
	Data        any       `json:"data,omitempty"`
}

// PipelineEventListener receives live pipeline and agent events scoped to an execution.
type PipelineEventListener func(Event)

// Option configures optional runtime behavior on Pipeline.
type Option func(*Pipeline)

// WithEventListener attaches an optional listener to receive live agent events during execution.
func WithEventListener(listener agent.EventListener) Option {
	return func(p *Pipeline) {
		p.eventSink = listener
	}
}

// WithPipelineEventListener attaches an optional listener for all pipeline step,
// execution lifecycle, and agent events.
func WithPipelineEventListener(listener PipelineEventListener) Option {
	return func(p *Pipeline) {
		p.pipelineSink = listener
	}
}

// WithCancelRegistry attaches an optional registry so active executions can be
// cancelled on demand from API handlers.
func WithCancelRegistry(reg *CancelRegistry) Option {
	return func(p *Pipeline) {
		p.cancels = reg
	}
}

// Pipeline orchestrates the sequential code-to-PR execution stages with
// PostgreSQL step checkpointing and guaranteed sandbox teardown.
type Pipeline struct {
	queries      gen.Querier
	sandboxes    sandbox.Manager
	vcs          vcs.Provider
	agents       AgentFactory
	artifacts    artifact.Store
	sandboxCfg   config.SandboxConfig
	agentCfg     config.AgentConfig
	workflowCfg  config.WorkflowConfig
	eventSink    agent.EventListener
	pipelineSink PipelineEventListener
	cancels      *CancelRegistry
	mainActions  []Action
	cleanup      Action
}

// NewPipeline constructs a Pipeline with all required subsystem dependencies.
// Passing nil for any mandatory dependency panics immediately.
func NewPipeline(
	queries gen.Querier,
	sandboxes sandbox.Manager,
	vcsProvider vcs.Provider,
	agentFactory AgentFactory,
	artifactStore artifact.Store,
	sandboxCfg config.SandboxConfig,
	agentCfg config.AgentConfig,
	workflowCfg config.WorkflowConfig,
	opts ...Option,
) *Pipeline {
	if queries == nil {
		panic("workflow: queries cannot be nil")
	}
	if sandboxes == nil {
		panic("workflow: sandbox manager cannot be nil")
	}
	if vcsProvider == nil {
		panic("workflow: vcs provider cannot be nil")
	}
	if agentFactory == nil {
		panic("workflow: agent factory cannot be nil")
	}
	if artifactStore == nil {
		panic("workflow: artifact store cannot be nil")
	}

	p := &Pipeline{
		queries:     queries,
		sandboxes:   sandboxes,
		vcs:         vcsProvider,
		agents:      agentFactory,
		artifacts:   artifactStore,
		sandboxCfg:  sandboxCfg,
		agentCfg:    agentCfg,
		workflowCfg: workflowCfg,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}

	p.mainActions = []Action{
		&createBoxAction{queries: queries, sandboxes: sandboxes, cfg: sandboxCfg},
		&checkoutAction{vcs: vcsProvider},
		&runAgentAction{factory: agentFactory, timeout: agentCfg.Timeout, eventSink: p.eventSink, pipelineSink: p.pipelineSink},
		&verifyAction{queries: queries, artifacts: artifactStore, cfg: workflowCfg},
		&deliverPRAction{vcs: vcsProvider, draftPR: workflowCfg.DraftPR},
	}
	p.cleanup = &cleanupAction{}

	return p
}

// Execute runs the full pipeline for the given execution ID, checkpointing every
// step transition to PostgreSQL and tearing down the sandbox on any exit path.
func (p *Pipeline) Execute(ctx context.Context, executionID uuid.UUID) (err error) {
	if executionID == uuid.Nil {
		return errors.New("workflow: execution id cannot be nil")
	}

	exec, err := p.queries.GetExecutionByID(ctx, executionID)
	if err != nil {
		return fmt.Errorf("load execution %s: %w", executionID, err)
	}

	if exec.Status == StatusCompleted || exec.Status == StatusCancelled {
		slog.Info("skipping terminal execution", "execution_id", executionID, "status", exec.Status)
		return nil
	}

	task, err := p.queries.GetTaskByID(ctx, exec.TaskID)
	if err != nil {
		return fmt.Errorf("load task %s for execution %s: %w", exec.TaskID, executionID, err)
	}

	if p.cancels != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		p.cancels.Register(exec.ID, cancel)
		defer func() {
			p.cancels.Unregister(exec.ID)
			cancel()
		}()
	}

	if _, err := p.queries.StartExecution(ctx, exec.ID); err != nil {
		return fmt.Errorf("mark execution running: %w", err)
	}
	if _, err := p.queries.UpdateTaskStatus(ctx, gen.UpdateTaskStatusParams{
		ID:     task.ID,
		Status: StatusRunning,
	}); err != nil {
		return fmt.Errorf("mark task running: %w", err)
	}

	p.emitPipelineEvent(Event{
		ExecutionID: exec.ID,
		Type:        "execution.started",
		Status:      StatusRunning,
		Data: map[string]any{
			"task_id":     task.ID,
			"workflow_id": exec.WorkflowID,
		},
	})

	stepsByID, err := p.ensureSteps(ctx, exec.ID)
	if err != nil {
		p.failWithoutSteps(exec.ID, task.ID, err)
		return err
	}

	state := &ExecutionState{
		Task:      task,
		Execution: exec,
		RepoDir:   defaultWorkspaceDir,
	}

	completedSteps := make(map[string]bool)
	var activeStep *gen.ExecutionStep

	defer func() {
		if r := recover(); r != nil {
			stack := string(debug.Stack())
			slog.Error("pipeline step panicked",
				"execution_id", exec.ID,
				"panic", r,
				"stack", stack,
			)
			panicErr := fmt.Errorf("pipeline panic: %v", r)
			if err == nil {
				err = panicErr
			} else {
				err = fmt.Errorf("%w (also panicked: %v)", err, r)
			}

			cleanupCtx, cancel := p.newCleanupContext()
			if activeStep != nil && !completedSteps[activeStep.StepID] {
				_ = p.completeStep(cleanupCtx, activeStep.ID, StatusFailed, nil, panicErr.Error())
				completedSteps[activeStep.StepID] = true
			}
			cancel()
		}

		cleanupCtx, cancel := p.newCleanupContext()
		defer cancel()

		p.skipRemainingMainSteps(cleanupCtx, stepsByID, completedSteps)
		p.runCleanup(cleanupCtx, state, stepsByID[StepCleanup], &err)
		p.finalizeExecution(cleanupCtx, state, err, ctx.Err())
	}()

	for _, action := range p.mainActions {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = fmt.Errorf("execution interrupted before %s: %w", action.ID(), ctxErr)
			return err
		}

		step := stepsByID[action.ID()]
		activeStep = &step
		state.CurrentStepID = step.ID

		if _, stepErr := p.queries.UpdateExecutionCurrentStep(ctx, gen.UpdateExecutionCurrentStepParams{
			ID:          exec.ID,
			CurrentStep: textValue(action.ID()),
		}); stepErr != nil {
			err = fmt.Errorf("update current step %s: %w", action.ID(), stepErr)
			return err
		}

		if _, stepErr := p.queries.StartExecutionStep(ctx, step.ID); stepErr != nil {
			err = fmt.Errorf("start step %s: %w", action.ID(), stepErr)
			return err
		}
		p.emitPipelineEvent(Event{
			ExecutionID: exec.ID,
			Type:        "step.started",
			StepID:      action.ID(),
			Status:      StatusRunning,
		})

		res, stepErr := action.Run(ctx, state)
		if stepErr != nil {
			cleanupCtx, cancel := p.newCleanupContext()
			var output any
			if res != nil {
				output = res.Output
			}
			isCancelled := errors.Is(stepErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
			failedStatus := StatusFailed
			stepErrMsg := stepErr.Error()
			if isCancelled {
				failedStatus = StatusCancelled
				stepErrMsg = ""
			}
			_ = p.completeStep(cleanupCtx, step.ID, failedStatus, output, stepErrMsg)
			cancel()
			p.emitPipelineEvent(Event{
				ExecutionID: exec.ID,
				Type:        "step." + failedStatus,
				StepID:      action.ID(),
				Status:      failedStatus,
				Data: map[string]any{
					"error":  stepErrMsg,
					"output": output,
				},
			})
			completedSteps[action.ID()] = true
			activeStep = nil

			err = fmt.Errorf("step %s: %w", action.ID(), stepErr)
			return err
		}

		stepStatus := StatusCompleted
		var output any
		if res != nil {
			output = res.Output
			if res.Skipped {
				stepStatus = StatusSkipped
			}
		}

		if saveErr := p.completeStep(ctx, step.ID, stepStatus, output, ""); saveErr != nil {
			cleanupCtx, cancel := p.newCleanupContext()
			_ = p.completeStep(cleanupCtx, step.ID, StatusFailed, output, saveErr.Error())
			cancel()
			completedSteps[action.ID()] = true
			activeStep = nil

			err = fmt.Errorf("checkpoint step %s: %w", action.ID(), saveErr)
			return err
		}

		p.emitPipelineEvent(Event{
			ExecutionID: exec.ID,
			Type:        "step." + stepStatus,
			StepID:      action.ID(),
			Status:      stepStatus,
			Data:        output,
		})

		completedSteps[action.ID()] = true
		activeStep = nil
	}

	return nil
}

func (p *Pipeline) ensureSteps(ctx context.Context, executionID uuid.UUID) (map[string]gen.ExecutionStep, error) {
	existing, err := p.queries.ListStepsByExecution(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("list execution steps: %w", err)
	}

	byID := make(map[string]gen.ExecutionStep, len(existing))
	for _, s := range existing {
		byID[s.StepID] = s
	}

	ordered := make([]string, 0, len(p.mainActions)+1)
	for _, a := range p.mainActions {
		ordered = append(ordered, a.ID())
	}
	ordered = append(ordered, p.cleanup.ID())

	for idx, stepID := range ordered {
		if _, exists := byID[stepID]; exists {
			continue
		}
		created, err := p.queries.CreateExecutionStep(ctx, gen.CreateExecutionStepParams{
			ExecutionID: executionID,
			StepOrder:   int32(idx + 1),
			StepID:      stepID,
			Status:      StatusPending,
		})
		if err != nil {
			return nil, fmt.Errorf("create execution step %s: %w", stepID, err)
		}
		byID[stepID] = created
	}

	return byID, nil
}

func (p *Pipeline) skipRemainingMainSteps(ctx context.Context, stepsByID map[string]gen.ExecutionStep, completed map[string]bool) {
	for _, action := range p.mainActions {
		if completed[action.ID()] {
			continue
		}
		step, ok := stepsByID[action.ID()]
		if !ok {
			continue
		}
		_ = p.completeStep(ctx, step.ID, StatusSkipped, map[string]any{
			"reason": "prior stage halted execution",
		}, "")
		p.emitPipelineEvent(Event{
			ExecutionID: step.ExecutionID,
			Type:        "step.skipped",
			StepID:      action.ID(),
			Status:      StatusSkipped,
		})
	}
}

func (p *Pipeline) runCleanup(ctx context.Context, state *ExecutionState, cleanupStep gen.ExecutionStep, primaryErr *error) {
	if cleanupStep.ID == uuid.Nil {
		if state.Sandbox != nil {
			_ = state.Sandbox.Stop(ctx)
		}
		return
	}

	_, _ = p.queries.UpdateExecutionCurrentStep(ctx, gen.UpdateExecutionCurrentStepParams{
		ID:          state.Execution.ID,
		CurrentStep: textValue(StepCleanup),
	})
	_, _ = p.queries.StartExecutionStep(ctx, cleanupStep.ID)
	p.emitPipelineEvent(Event{
		ExecutionID: state.Execution.ID,
		Type:        "step.started",
		StepID:      StepCleanup,
		Status:      StatusRunning,
	})

	res, cleanupErr := p.cleanup.Run(ctx, state)
	if cleanupErr != nil {
		slog.Error("sandbox cleanup failed",
			"execution_id", state.Execution.ID,
			"error", cleanupErr,
		)
		_ = p.completeStep(ctx, cleanupStep.ID, StatusFailed, nil, cleanupErr.Error())
		p.emitPipelineEvent(Event{
			ExecutionID: state.Execution.ID,
			Type:        "step.failed",
			StepID:      StepCleanup,
			Status:      StatusFailed,
			Data:        map[string]any{"error": cleanupErr.Error()},
		})
		if *primaryErr == nil {
			*primaryErr = fmt.Errorf("step %s: %w", StepCleanup, cleanupErr)
		} else {
			*primaryErr = fmt.Errorf("%w (cleanup also failed: %v)", *primaryErr, cleanupErr)
		}
		return
	}

	status := StatusCompleted
	var output any
	if res != nil {
		output = res.Output
		if res.Skipped {
			status = StatusSkipped
		}
	}
	_ = p.completeStep(ctx, cleanupStep.ID, status, output, "")
	p.emitPipelineEvent(Event{
		ExecutionID: state.Execution.ID,
		Type:        "step." + status,
		StepID:      StepCleanup,
		Status:      status,
		Data:        output,
	})
}

func (p *Pipeline) finalizeExecution(ctx context.Context, state *ExecutionState, execErr, runCtxErr error) {
	status := StatusCompleted
	var errText pgtype.Text
	if execErr != nil {
		if errors.Is(execErr, context.Canceled) || errors.Is(runCtxErr, context.Canceled) {
			status = StatusCancelled
		} else {
			status = StatusFailed
			errText = textValue(execErr.Error())
		}
	}

	var prURL pgtype.Text
	if state.PR != nil && state.PR.HTMLURL != "" {
		prURL = textValue(state.PR.HTMLURL)
	}

	summary := buildResultSummary(state, status, execErr)
	summaryBytes, marshalErr := json.Marshal(summary)
	if marshalErr != nil {
		summaryBytes = nil
	}

	if _, dbErr := p.queries.CompleteExecution(ctx, gen.CompleteExecutionParams{
		ID:            state.Execution.ID,
		Status:        status,
		ResultSummary: summaryBytes,
		ErrorMessage:  errText,
		PrUrl:         prURL,
	}); dbErr != nil {
		slog.Error("failed to finalize execution record",
			"execution_id", state.Execution.ID,
			"error", dbErr,
		)
	}

	if _, dbErr := p.queries.UpdateTaskStatus(ctx, gen.UpdateTaskStatusParams{
		ID:     state.Task.ID,
		Status: status,
	}); dbErr != nil {
		slog.Error("failed to finalize task status",
			"task_id", state.Task.ID,
			"error", dbErr,
		)
	}

	p.emitPipelineEvent(Event{
		ExecutionID: state.Execution.ID,
		Type:        "execution." + status,
		Status:      status,
		Data:        summary,
	})
}

func (p *Pipeline) emitPipelineEvent(ev Event) {
	if p.pipelineSink == nil {
		return
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	p.pipelineSink(ev)
}

func (p *Pipeline) failWithoutSteps(execID, taskID uuid.UUID, execErr error) {
	cleanupCtx, cancel := p.newCleanupContext()
	defer cancel()

	_, _ = p.queries.CompleteExecution(cleanupCtx, gen.CompleteExecutionParams{
		ID:           execID,
		Status:       StatusFailed,
		ErrorMessage: textValue(execErr.Error()),
	})
	_, _ = p.queries.UpdateTaskStatus(cleanupCtx, gen.UpdateTaskStatusParams{
		ID:     taskID,
		Status: StatusFailed,
	})
}

func (p *Pipeline) completeStep(ctx context.Context, stepID uuid.UUID, status string, output any, errMsg string) error {
	var outBytes []byte
	if output != nil {
		encoded, err := json.Marshal(output)
		if err != nil {
			return fmt.Errorf("marshal step output: %w", err)
		}
		outBytes = encoded
	}

	_, err := p.queries.CompleteExecutionStep(ctx, gen.CompleteExecutionStepParams{
		ID:           stepID,
		Status:       status,
		Output:       outBytes,
		ErrorMessage: textValue(errMsg),
	})
	return err
}

func (p *Pipeline) newCleanupContext() (context.Context, context.CancelFunc) {
	timeout := p.workflowCfg.CleanupTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return context.WithTimeout(context.Background(), timeout)
}

func buildResultSummary(state *ExecutionState, status string, execErr error) map[string]any {
	summary := map[string]any{
		"status": status,
	}
	if state.Branch != "" {
		summary["branch"] = state.Branch
	}
	if state.Sandbox != nil {
		summary["sandbox_id"] = state.Sandbox.ID()
	}
	if state.AgentRes != nil {
		summary["agent_iterations"] = state.AgentRes.Iterations
		summary["agent_status"] = state.AgentRes.Status
		if state.AgentRes.FinalAnswer != "" {
			summary["final_answer"] = state.AgentRes.FinalAnswer
		}
	}
	if len(state.Artifacts) > 0 {
		summary["artifacts_count"] = len(state.Artifacts)
	}
	if state.PR != nil {
		summary["pr_number"] = state.PR.Number
		summary["pr_url"] = state.PR.HTMLURL
	}
	if execErr != nil {
		summary["error"] = execErr.Error()
	}
	return summary
}

func textValue(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}
