-- +goose Up
CREATE UNIQUE INDEX ticket_handovers_one_pending_per_ticket
ON ticket_handovers (ticket_id)
WHERE status = 'Pending';

-- +goose Down
DROP INDEX IF EXISTS ticket_handovers_one_pending_per_ticket;
