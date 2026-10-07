-- name: CreateUser :one
INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
VALUES (
    gen_random_uuid(), NOW(), NOW(), $1, $2, $3, TRUE
)
RETURNING *;

-- name: GetUserById :one
SELECT * FROM users WHERE id = $1;

-- name: LockUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: ListUsers :many
SELECT * FROM users
ORDER BY email;

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: UpdateUserPassword :one
UPDATE users 
SET hashed_password = $1, 
    requires_password_change = FALSE,
    updated_at = NOW()
WHERE id = $2
RETURNING *;

-- name: UpdateUserRole :one
UPDATE users
SET role = $1,
    updated_at = NOW()
WHERE id = $2
RETURNING *;
