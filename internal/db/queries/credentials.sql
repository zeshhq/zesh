-- name: CreateCredential :one
INSERT INTO credentials (
    user_id,
    name,
    provider,
    key_id,
    encrypted_secret,
    metadata
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING *;

-- name: GetCredentialByID :one
SELECT * FROM credentials
WHERE id = $1 LIMIT 1;

-- name: GetUserCredentialByProvider :one
SELECT * FROM credentials
WHERE user_id = $1 AND provider = $2
ORDER BY updated_at DESC
LIMIT 1;

-- name: GetSystemCredentialByProvider :one
SELECT * FROM credentials
WHERE user_id IS NULL AND provider = $1
ORDER BY updated_at DESC
LIMIT 1;

-- name: ListCredentialsByUser :many
SELECT * FROM credentials
WHERE user_id = $1
ORDER BY provider, name;

-- name: ListSystemCredentials :many
SELECT * FROM credentials
WHERE user_id IS NULL
ORDER BY provider, name;

-- name: DeleteCredential :exec
DELETE FROM credentials
WHERE id = $1;

