-- name: CreateExecution :one
INSERT INTO executions (
    task_id,
    workflow_id,
    status
) VALUES (
    $1, $2, $3
)
RETURNING *;

-- name: GetExecutionByID :one
SELECT * FROM executions
WHERE id = $1 LIMIT 1;

-- name: ListExecutionsByTask :many
SELECT * FROM executions
WHERE task_id = $1
ORDER BY created_at DESC;

-- name: ListExecutions :many
SELECT * FROM executions
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CancelExecution :one
UPDATE executions
SET
    status = 'cancelled',
    finished_at = now(),
    error_message = COALESCE($2, error_message),
    updated_at = now()
WHERE id = $1 AND status IN ('pending', 'running')
RETURNING *;

-- name: UpdateExecutionStatus :one
UPDATE executions
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: StartExecution :one
UPDATE executions
SET status = 'running', started_at = now(), updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateExecutionCurrentStep :one
UPDATE executions
SET current_step = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetExecutionSandboxID :one
UPDATE executions
SET sandbox_id = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CompleteExecution :one
UPDATE executions
SET
    status = $2,
    finished_at = now(),
    result_summary = $3,
    error_message = $4,
    pr_url = $5,
    updated_at = now()
WHERE id = $1
RETURNING *;

