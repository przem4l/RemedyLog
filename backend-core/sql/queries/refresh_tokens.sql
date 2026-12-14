-- Refresh tokens are stored as auth.HashOpaqueToken(raw); every query takes
-- the hash, never the raw bearer value.

-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (token_hash, created_at, updated_at, user_id, expires_at, revoked_at)
VALUES (
    $1, NOW(), NOW(), $2, $3, NULL
)
RETURNING *;

-- name: GetRefreshToken :one
SELECT * FROM refresh_tokens
WHERE token_hash = $1;

-- name: ClaimRefreshToken :one
UPDATE refresh_tokens
SET revoked_at = NOW(),
    updated_at = NOW()
WHERE token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > NOW()
RETURNING *;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens
SET revoked_at = NOW(),
    updated_at = NOW()
WHERE token_hash = $1;

-- name: RevokeAllRefreshTokensForUser :exec
UPDATE refresh_tokens
SET revoked_at = NOW(),
    updated_at = NOW()
WHERE user_id = $1
  AND revoked_at IS NULL;

-- name: DeleteRefreshTokensForUser :exec
-- Used on a password change: a pre-change token is then unknown (plain 401),
-- not revoked, so presenting it later is not treated as reuse.
DELETE FROM refresh_tokens
WHERE user_id = $1;
