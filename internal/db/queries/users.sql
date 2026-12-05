-- name: CreateUser :one
INSERT INTO users (
    github_id,
    github_login,
    email,
    role
) VALUES (
    $1, $2, $3, $4
)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = $1 LIMIT 1;

-- name: GetUserByGithubID :one
SELECT * FROM users
WHERE github_id = $1 LIMIT 1;

-- name: ListUsers :many
SELECT * FROM users
ORDER BY created_at DESC;

-- name: UpdateUserRole :one
UPDATE users
SET role = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateUserProfile :one
UPDATE users
SET github_login = $2, email = $3, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CountUsers :one
SELECT count(*) FROM users;

