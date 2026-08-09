-- name: GetTeamStats :one
SELECT 
    COUNT(*) as total_tickets,
    COUNT(*) FILTER (WHERE status = 'Open' AND assigned_to IS NULL) as open_tickets,
    COUNT(*) FILTER (WHERE status IN ('Solved', 'Client Approved', 'Closed')) as resolved_tickets,
    COUNT(*) FILTER (WHERE status = 'Open' AND assigned_to IS NOT NULL) as in_progress_tickets
FROM tickets;

-- name: GetTechnicianPerformance :one
SELECT 
    COUNT(*) FILTER (WHERE status IN ('Solved', 'Client Approved', 'Closed')) as resolved_tickets,
    COUNT(*) FILTER (WHERE status NOT IN ('Solved', 'Client Approved', 'Closed')) as active_tickets
FROM tickets
WHERE assigned_to = $1;

-- name: CreateRoutingRule :one
INSERT INTO routing_rules (id, category, subcategory, assigned_to)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetAllRoutingRules :many
SELECT * FROM routing_rules;

-- name: GetSLABreachRate :one
SELECT 
    COUNT(*) as total_resolved,
    COUNT(*) FILTER (WHERE updated_at > sla_deadline) as breached_count
FROM tickets
WHERE status IN ('Solved', 'Client Approved', 'Closed');

-- name: GetWorkloadDistribution :many
SELECT 
    users.id, 
    users.email, 
    COUNT(tickets.id) as active_tickets
FROM users
LEFT JOIN tickets ON tickets.assigned_to = users.id
    AND tickets.status NOT IN ('Solved', 'Client Approved', 'Closed')
WHERE users.role IN ('junior', 'mid', 'senior', 'admin')
GROUP BY users.id, users.email
ORDER BY active_tickets DESC;

-- name: GetCategoryBottlenecks :many
SELECT 
    category,
    COUNT(*) as ticket_count
FROM tickets
GROUP BY category
ORDER BY ticket_count DESC;
