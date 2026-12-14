-- token_version invalidates every access token of a user at once. Access
-- tokens carry it as the "tv" claim; middlewareAuth answers 401 when the
-- claim differs from the stored value. A password reset or first-login
-- change bumps it (UpdateUserPassword), and so does refresh-token reuse
-- (BumpUserTokenVersion).
-- Tokens signed before this migration have no claim, which counts as 0, so
-- they keep working until they expire.

-- +goose Up
ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN token_version;
