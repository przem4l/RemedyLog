-- name: GetSLAHours :one
SELECT deadline_hours 
FROM sla_settings 
WHERE priority_level = $1;

-- name: UpdateSLAHours :one
UPDATE sla_settings
SET deadline_hours = $2, updated_at = NOW()
WHERE priority_level = $1
RETURNING *;
