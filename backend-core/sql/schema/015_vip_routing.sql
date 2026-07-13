-- +goose Up
CREATE TABLE vip_routings (
    id UUID PRIMARY KEY,
    client_id UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    technician_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE vip_routings;
