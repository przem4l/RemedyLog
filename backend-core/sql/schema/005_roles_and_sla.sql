-- +goose Up

ALTER TABLE users ADD COLUMN role VARCHAR(50) NOT NULL
DEFAULT 'client';

ALTER TABLE tickets ADD COLUMN priority VARCHAR(50) NOT NULL DEFAULT 'Low';
ALTER TABLE tickets ADD COLUMN sla_deadline TIMESTAMP;
ALTER TABLE tickets ADD COLUMN assigned_to UUID REFERENCES users(id) ON DELETE SET NULL;

-- +goose Down

ALTER TABLE tickets DROP COLUMN assigned_to;
ALTER TABLE tickets DROP COLUMN sla_deadline;
ALTER TABLE tickets DROP COLUMN priority;
ALTER TABLE users DROP COLUMN role;
