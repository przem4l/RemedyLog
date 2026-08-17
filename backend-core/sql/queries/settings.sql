-- name: GetSLAHours :one
SELECT deadline_hours 
FROM sla_settings 
WHERE priority_level = $1;

-- name: UpdateSLAHours :one
UPDATE sla_settings
SET deadline_hours = $2, updated_at = NOW()
WHERE priority_level = $1
RETURNING *;

-- name: GetGlobalSetting :one
SELECT value FROM global_settings
WHERE key = $1;

-- name: GetBusinessHoursSettings :many
SELECT key, value FROM global_settings
WHERE key IN (
    'business_hours_start',
    'business_hours_end',
    'business_days',
    'business_timezone'
);

-- name: UpdateGlobalSetting :one
UPDATE global_settings
SET value = $2, updated_at = NOW()
WHERE key = $1
RETURNING *;

-- name: UpdateRoleLimit :one
UPDATE role_settings
SET max_concurrent_tickets = $2, updated_at = NOW()
WHERE role_name = $1
RETURNING *;

-- name: GetAllRoleLimits :many
SELECT * FROM role_settings;

-- name: GetRoleLimitByRole :one
SELECT * FROM role_settings WHERE role_name = $1;