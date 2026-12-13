-- name: GetSLAHours :one
SELECT deadline_hours 
FROM sla_settings 
WHERE priority_level = $1;

-- name: GetAllSLASettings :many
SELECT *
FROM sla_settings
ORDER BY
    CASE priority_level
        WHEN 'Critical' THEN 1
        WHEN 'High' THEN 2
        WHEN 'Medium' THEN 3
        WHEN 'Low' THEN 4
        ELSE 5
    END;

-- name: UpdateSLAHours :one
UPDATE sla_settings
SET deadline_hours = $2, updated_at = NOW()
WHERE priority_level = $1
RETURNING *;

-- name: GetGlobalSetting :one
SELECT value FROM global_settings
WHERE key = $1;

-- name: GetAllGlobalSettings :many
SELECT *
FROM global_settings
ORDER BY key;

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

-- name: TimezoneExists :one
-- Analytics buckets with AT TIME ZONE, so business_timezone must be a zone
-- this server's tzdata lists (the Debian image has no legacy links such as
-- US/Eastern, and CET there is a fixed-offset abbreviation).
SELECT EXISTS (
    SELECT 1 FROM pg_catalog.pg_timezone_names WHERE name = sqlc.arg(name)::text
)::bool;
