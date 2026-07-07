-- +goose Up
ALTER TABLE tickets ADD COLUMN category VARCHAR(255) NOT NULL DEFAULT 'Other';
ALTER TABLE tickets ADD COLUMN subcategory VARCHAR(255);

-- +goose Down
ALTER TABLE tickets DROP COLUMN category;
ALTER TABLE tickets DROP COLUMN subcategory;