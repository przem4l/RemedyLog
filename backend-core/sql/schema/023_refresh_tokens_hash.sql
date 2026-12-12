-- Store refresh tokens as SHA-256 hex digests instead of raw bearer values.
-- Existing rows are hashed in place with the same function as
-- auth.HashOpaqueToken (SHA-256 of the UTF-8 bytes, lowercase hex), so
-- sessions issued before this migration keep working.
-- Down cannot recover raw tokens from hashes: it deletes every refresh token
-- (all users must log in again) and renames the column back.

-- +goose Up
ALTER TABLE refresh_tokens RENAME COLUMN token TO token_hash;

UPDATE refresh_tokens
SET token_hash = encode(sha256(convert_to(token_hash, 'UTF8')), 'hex');

-- +goose Down
DELETE FROM refresh_tokens;

ALTER TABLE refresh_tokens RENAME COLUMN token_hash TO token;
