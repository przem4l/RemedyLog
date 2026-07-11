-- +goose Up
ALTER TABLE tickets ADD COLUMN suspended_at TIMESTAMP;

-- +goose Down
ALTER TABLE tickets DROP COLUMN suspended_at;
