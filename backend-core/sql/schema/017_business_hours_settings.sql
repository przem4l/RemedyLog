-- +goose Up
INSERT INTO global_settings (key, value) VALUES
    ('business_hours_start', '09:00'),
    ('business_hours_end', '17:00'),
    ('business_days', '1,2,3,4,5'),
    ('business_timezone', 'Europe/Warsaw')
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM global_settings WHERE key IN (
    'business_hours_start',
    'business_hours_end',
    'business_days',
    'business_timezone'
);
