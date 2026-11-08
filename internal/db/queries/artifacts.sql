-- name: CreateArtifact :one
INSERT INTO artifacts (
    execution_id,
    step_id,
    type,
    name,
    path,
    size_bytes,
    mime_type
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetArtifactByID :one
SELECT * FROM artifacts
WHERE id = $1 LIMIT 1;

-- name: ListArtifactsByExecution :many
SELECT * FROM artifacts
WHERE execution_id = $1
ORDER BY created_at ASC;

-- name: ListArtifactsByStep :many
SELECT * FROM artifacts
WHERE step_id = $1
ORDER BY created_at ASC;

