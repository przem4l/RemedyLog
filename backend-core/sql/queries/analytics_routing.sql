-- name: GetTeamStats :one
SELECT 
    COUNT(*) as total_tickets,
    COUNT(*) FILTER (WHERE status = 'Open' AND assigned_to IS NULL) as open_tickets,
    COUNT(*) FILTER (WHERE status IN ('Solved', 'Client Approved', 'Closed')) as resolved_tickets,
    COUNT(*) FILTER (WHERE status = 'Open' AND assigned_to IS NOT NULL) as in_progress_tickets
FROM tickets
WHERE deleted_at IS NULL;

-- name: GetTechnicianPerformance :one
SELECT 
    COUNT(*) FILTER (WHERE status IN ('Solved', 'Client Approved', 'Closed')) as resolved_tickets,
    COUNT(*) FILTER (WHERE status NOT IN ('Solved', 'Client Approved', 'Closed')) as active_tickets
FROM tickets
WHERE assigned_to = $1 AND deleted_at IS NULL;

-- name: CreateRoutingRule :one
INSERT INTO routing_rules (id, category, subcategory, assigned_to)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetAllRoutingRules :many
-- selectAutoAssignee takes the first matching rule, so a category+subcategory
-- rule must come before the category-only rule of the same category.
SELECT * FROM routing_rules
ORDER BY subcategory IS NULL, created_at, id;

-- name: DeleteRoutingRule :execrows
DELETE FROM routing_rules WHERE id = $1;

-- name: GetSLABreachRate :one
SELECT 
    COUNT(*) as total_resolved,
    COUNT(*) FILTER (WHERE updated_at > sla_deadline) as breached_count
FROM tickets
WHERE status IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL;

-- name: GetWorkloadDistribution :many
SELECT 
    users.id, 
    users.email, 
    COUNT(tickets.id) as active_tickets
FROM users
LEFT JOIN tickets ON tickets.assigned_to = users.id
    AND tickets.status NOT IN ('Solved', 'Client Approved', 'Closed')
    AND tickets.deleted_at IS NULL
WHERE users.role IN ('junior', 'mid', 'senior', 'admin')
GROUP BY users.id, users.email
ORDER BY active_tickets DESC;

-- name: GetAssigneeSlaStats :many
SELECT
    users.id,
    users.email,
    COALESCE(role_settings.max_concurrent_tickets, 0)::bigint AS cap,
    COUNT(tickets.id)::bigint AS active_tickets,
    COUNT(*) FILTER (
        WHERE tickets.id IS NOT NULL
          AND tickets.is_suspended = FALSE
          AND tickets.sla_deadline IS NOT NULL
          AND tickets.sla_deadline <= NOW()
    )::bigint AS breached,
    COUNT(*) FILTER (
        WHERE tickets.id IS NOT NULL
          AND tickets.is_suspended = FALSE
          AND tickets.sla_deadline IS NOT NULL
          AND tickets.sla_deadline > NOW()
          AND tickets.sla_deadline <= NOW() + interval '8 hours'
    )::bigint AS at_risk,
    COUNT(*) FILTER (
        WHERE tickets.id IS NOT NULL
          AND tickets.is_suspended = TRUE
    )::bigint AS paused
FROM users
LEFT JOIN role_settings ON role_settings.role_name = users.role
LEFT JOIN tickets ON tickets.assigned_to = users.id
    AND tickets.status NOT IN ('Solved', 'Client Approved', 'Closed')
    AND tickets.deleted_at IS NULL
WHERE users.role IN ('junior', 'mid', 'senior', 'admin')
GROUP BY users.id, users.email, role_settings.max_concurrent_tickets
ORDER BY active_tickets DESC, users.email;

-- name: GetInboxPriorityCounts :many
SELECT
    priority,
    COUNT(*)::bigint AS ticket_count
FROM tickets
WHERE deleted_at IS NULL
  AND status = 'Open'
  AND assigned_to IS NULL
GROUP BY priority
ORDER BY CASE priority
    WHEN 'Critical' THEN 0
    WHEN 'High' THEN 1
    WHEN 'Medium' THEN 2
    WHEN 'Low' THEN 3
    ELSE 4
END;

-- name: GetOldestInboxTickets :many
SELECT id, title, priority, created_at
FROM tickets
WHERE deleted_at IS NULL
  AND status = 'Open'
  AND assigned_to IS NULL
ORDER BY created_at ASC
LIMIT 5;

-- name: GetCategoryBottlenecks :many
SELECT
    category,
    subcategory,
    COUNT(*)::bigint AS ticket_count
FROM tickets
WHERE deleted_at IS NULL
  AND created_at >= sqlc.arg(range_start)
  AND created_at < sqlc.arg(range_end)
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR assigned_to = sqlc.narg(assignee_id))
GROUP BY category, subcategory
ORDER BY ticket_count DESC, category, subcategory;

-- name: GetOldestTicketCreatedAt :one
SELECT created_at
FROM tickets
WHERE deleted_at IS NULL
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR assigned_to = sqlc.narg(assignee_id))
ORDER BY created_at ASC
LIMIT 1;

-- name: CountTicketsCreatedInRange :many
SELECT
    ((date_trunc(sqlc.arg(trunc)::text, created_at AT TIME ZONE sqlc.arg(tz)::text)
        AT TIME ZONE sqlc.arg(tz)::text))::timestamptz AS bucket,
    COUNT(*)::bigint AS ticket_count
FROM tickets
WHERE deleted_at IS NULL
  AND created_at >= sqlc.arg(range_start)
  AND created_at < sqlc.arg(range_end)
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR assigned_to = sqlc.narg(assignee_id))
GROUP BY 1
ORDER BY 1;

-- name: CountTicketsResolvedInRange :many
SELECT
    ((date_trunc(sqlc.arg(trunc)::text, updated_at AT TIME ZONE sqlc.arg(tz)::text)
        AT TIME ZONE sqlc.arg(tz)::text))::timestamptz AS bucket,
    COUNT(*)::bigint AS ticket_count
FROM tickets
WHERE deleted_at IS NULL
  AND status IN ('Solved', 'Client Approved', 'Closed')
  AND updated_at >= sqlc.arg(range_start)
  AND updated_at < sqlc.arg(range_end)
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR assigned_to = sqlc.narg(assignee_id))
GROUP BY 1
ORDER BY 1;
