-- +goose Up

CREATE TABLE role_settings (
    role_name VARCHAR(50) PRIMARY KEY,
    max_concurrent_tickets INT NOT NULL DEFAULT 3,
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

INSERT INTO role_settings (role_name, max_concurrent_tickets) VALUES 
('junior', 3),
('mid', 5),
('senior', 10),
('admin', 999);

ALTER TABLE tickets ADD COLUMN is_suspended BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down

ALTER TABLE tickets DROP COLUMN is_suspended;
DROP TABLE role_settings;
