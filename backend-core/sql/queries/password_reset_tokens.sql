-- name: CreatePasswordResetToken :one
INSERT INTO password_reset_tokens (token_hash, user_id, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteUnusedPasswordResetTokensForUser :exec
DELETE FROM password_reset_tokens
WHERE user_id = $1
  AND used_at IS NULL;

-- name: ConsumePasswordResetToken :one
UPDATE password_reset_tokens
SET used_at = NOW()
WHERE token_hash = $1
  AND used_at IS NULL
  AND expires_at > NOW()
RETURNING *;

-- name: GetPasswordResetTokenUser :one
-- Reads the owner of a reset token without locking it, so reset can lock the
-- user row before it consumes the token (users first, like every other
-- credential write).
SELECT user_id FROM password_reset_tokens
WHERE token_hash = $1;
