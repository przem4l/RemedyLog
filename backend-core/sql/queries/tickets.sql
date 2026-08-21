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
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: GetTicketsForTechnician :many
SELECT * FROM tickets
WHERE user_id = $1
   OR assigned_to = $1
   OR (assigned_to IS NULL AND status = 'Open')
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: AssignTicket :one
UPDATE tickets 
SET assigned_to = $1, updated_at = NOW() 
WHERE id = $2 AND assigned_to IS NULL
RETURNING *;

-- name: SuspendTicket :one
UPDATE tickets 
SET is_suspended = TRUE, suspended_at = NOW(), updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2 AND is_suspended = FALSE
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
RETURNING *;

-- name: ResumeTicket :one
UPDATE tickets
SET is_suspended = FALSE,
    sla_deadline = $3,
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = $1 AND assigned_to = $2 AND is_suspended = TRUE
RETURNING *;

-- name: UnassignTicketOwner :one
UPDATE tickets 
SET assigned_to = NULL, 
    is_suspended = FALSE,
    sla_deadline = $3,
    suspended_at = NULL,
    updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
RETURNING *;

-- name: UnassignTicketAdmin :one
UPDATE tickets 
SET assigned_to = NULL, 
    is_suspended = FALSE,
    sla_deadline = $2,
    suspended_at = NULL,
    updated_at = NOW() 
WHERE id = $1
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
RETURNING *;

-- name: ForceAssignTicket :one
UPDATE tickets 
SET assigned_to = $1, 
    is_suspended = FALSE,
    sla_deadline = $3,
    suspended_at = NULL,
    updated_at = NOW() 
WHERE id = $2
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
RETURNING *;

-- name: TransferAssignedTicket :one
UPDATE tickets
SET assigned_to = sqlc.arg('assigned_to'),
    is_suspended = FALSE,
    sla_deadline = sqlc.arg('sla_deadline'),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg('id') AND assigned_to = sqlc.arg('from_user')
RETURNING *;

-- name: GetActiveTicketsCount :one
SELECT COUNT(*) 
FROM tickets 
WHERE assigned_to = $1 AND status NOT IN ('Solved', 'Client Approved', 'Closed');

-- name: GetTicketById :one
SELECT * FROM tickets WHERE id = $1;

-- name: ListUnassignedActiveTicketsByPriority :many
SELECT * FROM tickets
WHERE priority = $1
  AND assigned_to IS NULL
  AND status NOT IN ('Solved', 'Client Approved', 'Closed');

-- name: UpdateTicketSLADeadline :exec
UPDATE tickets
SET sla_deadline = $2,
    updated_at = NOW()
WHERE id = $1;

-- name: GetGlobalActiveTicketsCount :one
SELECT COUNT(*) FROM tickets WHERE status NOT IN ('Solved', 'Client Approved', 'Closed');

-- name: ResolveTicket :one
UPDATE tickets 
SET status = 'Solved', updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND is_suspended = FALSE
RETURNING *;

-- name: ClientApproveTicket :one
UPDATE tickets 
SET status = 'Client Approved', updated_at = NOW() 
WHERE id = $1 AND user_id = $2 AND status = 'Solved'
RETURNING *;

-- name: CloseTicket :one
UPDATE tickets 
SET status = 'Closed', updated_at = NOW() 
WHERE id = $1 AND status = 'Client Approved'
RETURNING *;
