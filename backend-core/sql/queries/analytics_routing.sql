-- name: GetTeamStats :one
SELECT 
    COUNT(*) as total_tickets,
    COUNT(*) FILTER (WHERE status = 'Open') as open_tickets,
    COUNT(*) FILTER (WHERE status = 'Resolved') as resolved_tickets,
    COUNT(*) FILTER (WHERE status = 'In Progress') as in_progress_tickets
FROM tickets;

-- name: GetTechnicianPerformance :one
SELECT 
    COUNT(*) FILTER (WHERE status = 'Resolved') as resolved_tickets,
    COUNT(*) FILTER (WHERE status = 'Open' OR status = 'In Progress') as active_tickets
FROM tickets
WHERE assigned_to = $1;

-- name: CreateRoutingRule :one
INSERT INTO routing_rules (id, keyword, assigned_to)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetAllRoutingRules :many
SELECT * FROM routing_rules;
