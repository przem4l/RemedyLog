-- +goose Up
ALTER TABLE routing_rules DROP COLUMN keyword;
ALTER TABLE routing_rules ADD COLUMN category VARCHAR(100) NOT NULL;
ALTER TABLE routing_rules ADD COLUMN subcategory VARCHAR(100);
ALTER TABLE routing_rules ADD CONSTRAINT unique_category_subcategory UNIQUE NULLS NOT DISTINCT (category, subcategory);

-- +goose Down
ALTER TABLE routing_rules DROP CONSTRAINT unique_category_subcategory;
ALTER TABLE routing_rules DROP COLUMN subcategory;
ALTER TABLE routing_rules DROP COLUMN category;
ALTER TABLE routing_rules ADD COLUMN keyword VARCHAR(100) NOT NULL UNIQUE;
