-- name: CreateVIPRouting :one
INSERT INTO vip_routings (id, client_id, technician_id, created_at)
VALUES (gen_random_uuid(), $1, $2, NOW())
RETURNING *;

-- name: GetVIPRoutingForClient :one
SELECT * FROM vip_routings WHERE client_id = $1;

-- name: GetAllVIPRoutings :many
SELECT * FROM vip_routings ORDER BY created_at DESC;

-- name: DeleteVIPRouting :execrows
DELETE FROM vip_routings WHERE id = $1;
