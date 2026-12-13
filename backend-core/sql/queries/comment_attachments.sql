-- name: CreateComment :one
INSERT INTO ticket_comments (ticket_id, user_id, content, created_at)
VALUES ($1, $2, $3, NOW())
RETURNING *;

-- name: GetCommentsForTicket :many
SELECT * FROM ticket_comments
WHERE ticket_id = $1
ORDER BY created_at ASC;

-- name: CreateAttachment :one
INSERT INTO ticket_attachments (ticket_id, user_id, file_name, file_url, mime_type, size_bytes, created_at)
VALUES ($1, $2, $3, $4, $5, $6, NOW())
RETURNING *;

-- name: GetAttachmentsForTicket :many
SELECT * FROM ticket_attachments
WHERE ticket_id = $1
ORDER BY created_at ASC;

-- name: GetAttachmentById :one
SELECT * FROM ticket_attachments
WHERE id = $1;

-- name: LockTicketForAttachment :one
-- Serializes attachment inserts on one ticket so the per-ticket cap holds
-- under concurrent uploads.
SELECT id, deleted_at FROM tickets
WHERE id = $1
FOR NO KEY UPDATE;

-- name: CountAttachmentsForTicket :one
SELECT COUNT(*) FROM ticket_attachments
WHERE ticket_id = $1;
