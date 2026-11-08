-- name: CreateExecutionStep :one
INSERT INTO execution_steps (
    execution_id,
    step_order,
    step_id,
    status
) VALUES (
    $1, $2, $3, $4
)
RETURNING *;

-- name: GetExecutionStepByID :one
SELECT * FROM execution_steps
WHERE id = $1 LIMIT 1;

-- name: ListStepsByExecution :many
SELECT * FROM execution_steps
WHERE execution_id = $1
ORDER BY step_order ASC;

-- name: StartExecutionStep :one
UPDATE execution_steps
SET
    status = 'running',
    started_at = now(),
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CompleteExecutionStep :one
UPDATE execution_steps
SET
    status = $2,
    output = $3,
    error_message = $4,
    finished_at = now(),
    updated_at = now()
WHERE id = $1
RETURNING *;

