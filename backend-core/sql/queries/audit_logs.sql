-- name: CreateAuditLog :one
INSERT INTO audit_logs (ticket_id, user_id, action, created_at)
VALUES ($1, $2, $3, NOW())
RETURNING *;

-- name: GetAuditLogsForTicket :many
SELECT * FROM audit_logs
WHERE ticket_id = $1
ORDER BY created_at DESC;
