-- name: CreateHandover :one
INSERT INTO ticket_handovers (id, ticket_id, from_user, to_user, reason)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetHandover :one
SELECT * FROM ticket_handovers WHERE id = $1;

-- name: UpdateHandoverStatus :one
UPDATE ticket_handovers
SET status = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: GetPendingHandoversForUser :many
SELECT * FROM ticket_handovers
WHERE to_user = $1 AND status = 'Pending';