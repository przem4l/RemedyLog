-- name: CreateUser :one
-- Inserts nothing (no row returned) when an account with the same email in
-- any letter case already exists.
INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
SELECT gen_random_uuid(), NOW(), NOW(), @email::varchar, @hashed_password::varchar, @role::varchar, TRUE
WHERE NOT EXISTS (SELECT 1 FROM users WHERE lower(email) = lower(@email::varchar))
RETURNING *;

-- name: GetUserById :one
SELECT * FROM users WHERE id = $1;

-- name: LockUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByEmail :one
-- Case-insensitive; new emails are stored lowercased. If legacy rows differ
-- only by case, the oldest one wins.
SELECT * FROM users WHERE lower(email) = lower(@email::varchar)
ORDER BY created_at, id
LIMIT 1;

-- name: ListUsers :many
SELECT * FROM users
ORDER BY email;

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: UpdateUserPassword :one
-- Bumping token_version makes every access token issued before the change
-- fail in middlewareAuth.
UPDATE users
SET hashed_password = $1,
    requires_password_change = FALSE,
    token_version = token_version + 1,
    updated_at = NOW()
WHERE id = $2
RETURNING *;

-- name: UpdateUserRole :one
UPDATE users
SET role = $1,
    updated_at = NOW()
WHERE id = $2
RETURNING *;

-- name: BumpUserTokenVersion :exec
-- Ends every access token of the user (refresh token reuse).
UPDATE users
SET token_version = token_version + 1,
    updated_at = NOW()
WHERE id = $1;
