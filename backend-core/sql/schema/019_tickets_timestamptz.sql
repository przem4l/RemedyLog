-- +goose Up
ALTER TABLE tickets
    ALTER COLUMN created_at TYPE TIMESTAMPTZ USING created_at AT TIME ZONE 'UTC',
    ALTER COLUMN updated_at TYPE TIMESTAMPTZ USING updated_at AT TIME ZONE 'UTC',
    ALTER COLUMN sla_deadline TYPE TIMESTAMPTZ USING sla_deadline AT TIME ZONE 'UTC',
    ALTER COLUMN suspended_at TYPE TIMESTAMPTZ USING suspended_at AT TIME ZONE 'UTC';

-- +goose Down
ALTER TABLE tickets
    ALTER COLUMN created_at TYPE TIMESTAMP USING created_at AT TIME ZONE 'UTC',
    ALTER COLUMN updated_at TYPE TIMESTAMP USING updated_at AT TIME ZONE 'UTC',
    ALTER COLUMN sla_deadline TYPE TIMESTAMP USING sla_deadline AT TIME ZONE 'UTC',
    ALTER COLUMN suspended_at TYPE TIMESTAMP USING suspended_at AT TIME ZONE 'UTC';
