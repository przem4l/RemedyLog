-- name: CreateTicket :one
INSERT INTO tickets (
    id, created_at, updated_at, title, description, status, user_id, category, subcategory, priority, sla_deadline, assigned_to
)
VALUES (
    gen_random_uuid(), NOW(), NOW(), $1, $2, 'Open', $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: GetTicketsForUser :many
SELECT * FROM tickets
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetAllTickets :many
SELECT * FROM tickets
ORDER BY created_at DESC;

-- name: GetRoleLimit :one
SELECT max_concurrent_tickets 
FROM role_settings 
WHERE role_name = $1;

-- name: AssignTicket :one
UPDATE tickets 
SET assigned_to = $1, updated_at = NOW() 
WHERE id = $2 
RETURNING *;

-- name: SuspendTicket :one
UPDATE tickets 
SET is_suspended = TRUE, suspended_at = NOW(), updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2
RETURNING *;
-- name: ResumeTicket :one
UPDATE tickets
SET is_suspended = FALSE,
    sla_deadline = sla_deadline + (NOW() - suspended_at),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = $1 AND assigned_to = $2 AND is_suspended = TRUE
RETURNING *;

-- name: UnassignTicketOwner :one
UPDATE tickets 
SET assigned_to = NULL, 
    is_suspended = FALSE,
    sla_deadline = CASE WHEN is_suspended = TRUE THEN sla_deadline + (NOW() - suspended_at) ELSE sla_deadline END,
    suspended_at = NULL,
    updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2
RETURNING *;

-- name: UnassignTicketAdmin :one
UPDATE tickets 
SET assigned_to = NULL, 
    is_suspended = FALSE,
    sla_deadline = CASE WHEN is_suspended = TRUE THEN sla_deadline + (NOW() - suspended_at) ELSE sla_deadline END,
    suspended_at = NULL,
    updated_at = NOW() 
WHERE id = $1
RETURNING *;

-- name: ForceAssignTicket :one
UPDATE tickets 
SET assigned_to = $1, 
    is_suspended = FALSE,
    sla_deadline = CASE WHEN is_suspended = TRUE THEN sla_deadline + (NOW() - suspended_at) ELSE sla_deadline END,
    suspended_at = NULL,
    updated_at = NOW() 
WHERE id = $2 
RETURNING *;

-- name: GetActiveTicketsCount :one
SELECT COUNT(*) 
FROM tickets 
WHERE assigned_to = $1 AND status NOT IN ('Solved', 'Client Approved', 'Closed');

-- name: GetTicketById :one
SELECT * FROM tickets WHERE id = $1;

-- name: UpdateUnassignedTicketSLAs :exec
UPDATE tickets 
SET sla_deadline = created_at + make_interval(hours => sqlc.arg(hours)::int),
    updated_at = NOW()
WHERE priority = sqlc.arg(priority) 
  AND assigned_to IS NULL 
  AND status NOT IN ('Solved', 'Client Approved', 'Closed');

-- name: GetGlobalActiveTicketsCount :one
SELECT COUNT(*) FROM tickets WHERE status NOT IN ('Solved', 'Client Approved', 'Closed');

-- name: ResolveTicket :one
UPDATE tickets 
SET status = 'Solved', updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2 AND status NOT IN ('Solved', 'Closed')
RETURNING *;

-- name: ClientApproveTicket :one
UPDATE tickets 
SET status = 'Client Approved', updated_at = NOW() 
WHERE id = $1 AND user_id = $2 AND status = 'Solved'
RETURNING *;

-- name: CloseTicket :one
UPDATE tickets 
SET status = 'Closed', updated_at = NOW() 
WHERE id = $1
RETURNING *;
