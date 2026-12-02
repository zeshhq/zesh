package queue

import (
	"errors"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

const KindExecuteTask = "execute_task"

var ErrInvalidJobArgs = errors.New("queue: invalid job arguments")

// ExecuteTaskArgs defines the strongly typed payload for executing a task workflow.
type ExecuteTaskArgs struct {
	TaskID      uuid.UUID `json:"task_id"`
	ExecutionID uuid.UUID `json:"execution_id"`
	WorkflowID  string    `json:"workflow_id,omitempty"`
}

// Kind identifies this job type in River's job registry.
func (ExecuteTaskArgs) Kind() string {
	return KindExecuteTask
}

// InsertOpts limits automatic retries so failed LLM/sandbox pipelines do not
// silently re-run and incur duplicate costs or side effects.
func (ExecuteTaskArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 1,
	}
}

// Validate checks that mandatory identifiers are populated before enqueueing or running.
func (a ExecuteTaskArgs) Validate() error {
	if a.TaskID == uuid.Nil {
		return errors.Join(ErrInvalidJobArgs, errors.New("task_id cannot be nil"))
	}
	if a.ExecutionID == uuid.Nil {
		return errors.Join(ErrInvalidJobArgs, errors.New("execution_id cannot be nil"))
	}
	return nil
}
