-- +goose Up

CREATE TABLE sla_settings (
    priority_level VARCHAR(50) PRIMARY KEY,
    deadline_hours INT NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

INSERT INTO sla_settings (priority_level, deadline_hours) VALUES 
('Critical', 1),
('High', 4),
('Medium', 24),
('Low', 48);

-- +goose Down

DROP TABLE sla_settings;
