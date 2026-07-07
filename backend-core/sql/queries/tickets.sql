-- name: CreateTicket :one
INSERT INTO tickets (id, created_at, updated_at, title, description, status, user_id, category, subcategory)
VALUES (
    gen_random_uuid(), NOW(), NOW(), $1, $2, 'Open', $3, $4, $5
)
RETURNING *;

-- name: GetTicketsForUser :many
SELECT * FROM tickets
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: GetAllTickets :many
SELECT * FROM tickets
ORDER BY created_at DESC;
