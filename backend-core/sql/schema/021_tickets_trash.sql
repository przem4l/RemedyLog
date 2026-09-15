-- +goose Up
ALTER TABLE tickets
    ADD COLUMN deleted_at TIMESTAMPTZ,
    ADD COLUMN deleted_by UUID REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX idx_tickets_deleted_at ON tickets (deleted_at)
    WHERE deleted_at IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_tickets_deleted_at;

ALTER TABLE tickets
    DROP COLUMN deleted_by,
    DROP COLUMN deleted_at;
