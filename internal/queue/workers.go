package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// PipelineRunner executes a workflow pipeline for the given execution ID.
type PipelineRunner interface {
	Execute(ctx context.Context, executionID uuid.UUID) error
}

// ExecuteTaskWorker processes ExecuteTaskArgs jobs by delegating to a PipelineRunner.
type ExecuteTaskWorker struct {
	river.WorkerDefaults[ExecuteTaskArgs]
	runner  PipelineRunner
	timeout time.Duration
}

// NewExecuteTaskWorker constructs an ExecuteTaskWorker with a mandatory PipelineRunner.
func NewExecuteTaskWorker(runner PipelineRunner, timeout time.Duration) *ExecuteTaskWorker {
	if runner == nil {
		panic("queue: pipeline runner cannot be nil")
	}
	return &ExecuteTaskWorker{
		runner:  runner,
		timeout: timeout,
	}
}

// Timeout overrides the client-level job timeout for task execution jobs.
func (w *ExecuteTaskWorker) Timeout(_ *river.Job[ExecuteTaskArgs]) time.Duration {
	if w.timeout > 0 {
		return w.timeout
	}
	return 45 * time.Minute
}

// Work executes the orchestrated pipeline for the job's execution ID.
func (w *ExecuteTaskWorker) Work(ctx context.Context, job *river.Job[ExecuteTaskArgs]) error {
	if err := job.Args.Validate(); err != nil {
		return river.JobCancel(err)
	}

	slog.Info("starting task execution job",
		"job_id", job.ID,
		"task_id", job.Args.TaskID,
		"execution_id", job.Args.ExecutionID,
		"workflow_id", job.Args.WorkflowID,
	)

	if err := w.runner.Execute(ctx, job.Args.ExecutionID); err != nil {
		slog.Error("task execution job failed",
			"job_id", job.ID,
			"task_id", job.Args.TaskID,
			"execution_id", job.Args.ExecutionID,
			"error", err,
		)
		return err
	}

	slog.Info("completed task execution job",
		"job_id", job.ID,
		"task_id", job.Args.TaskID,
		"execution_id", job.Args.ExecutionID,
	)
	return nil
}
