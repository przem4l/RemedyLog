-- +goose Up
CREATE TABLE routing_rules (
    id UUID PRIMARY KEY,
    keyword VARCHAR(100) NOT NULL UNIQUE,
    assigned_to UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE routing_rules;
