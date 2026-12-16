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
WHERE user_id = $1 AND deleted_at IS NULL
  AND (
    sqlc.arg(q)::text = ''
    OR title ILIKE '%' || sqlc.arg(q) || '%'
    OR (
      sqlc.arg(search_description)::bool
      AND (
        ' ' || regexp_replace(lower(description), '[^[:alnum:]]+', ' ', 'g') || ' '
      ) LIKE '% ' || lower(sqlc.arg(q)) || ' %'
    )
  )
  AND (
    sqlc.arg(assigned)::text = 'any'
    OR (sqlc.arg(assigned)::text = 'me' AND assigned_to = sqlc.arg(viewer_id))
    OR (sqlc.arg(assigned)::text = 'none' AND assigned_to IS NULL AND status = 'Open')
    OR (sqlc.arg(assigned)::text = 'user' AND assigned_to = sqlc.arg(assignee_id))
  )
  AND (NOT sqlc.arg(suspended)::bool OR is_suspended)
  AND (
    NOT sqlc.arg(breached)::bool
    OR (
      sla_deadline IS NOT NULL
      AND sla_deadline < NOW()
      AND is_suspended = FALSE
      AND status NOT IN ('Solved', 'Client Approved', 'Closed')
    )
  )
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
  AND (sqlc.arg(priority)::text = '' OR priority = sqlc.arg(priority))
  AND (sqlc.arg(category)::text = '' OR category = sqlc.arg(category))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR user_id = sqlc.narg(owner_id))
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'sla' THEN sla_deadline END ASC NULLS LAST,
  CASE WHEN sqlc.arg(sort)::text = 'priority' THEN
    CASE priority
      WHEN 'Critical' THEN 1
      WHEN 'High' THEN 2
      WHEN 'Medium' THEN 3
      WHEN 'Low' THEN 4
      ELSE 5
    END
  END ASC,
  CASE WHEN sqlc.arg(sort)::text = 'updated' THEN updated_at END DESC,
  created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetAllTickets :many
SELECT * FROM tickets
WHERE deleted_at IS NULL
  AND (
    sqlc.arg(q)::text = ''
    OR title ILIKE '%' || sqlc.arg(q) || '%'
    OR (
      sqlc.arg(search_description)::bool
      AND (
        ' ' || regexp_replace(lower(description), '[^[:alnum:]]+', ' ', 'g') || ' '
      ) LIKE '% ' || lower(sqlc.arg(q)) || ' %'
    )
  )
  AND (
    sqlc.arg(assigned)::text = 'any'
    OR (sqlc.arg(assigned)::text = 'me' AND assigned_to = sqlc.arg(viewer_id))
    OR (sqlc.arg(assigned)::text = 'none' AND assigned_to IS NULL AND status = 'Open')
    OR (sqlc.arg(assigned)::text = 'user' AND assigned_to = sqlc.arg(assignee_id))
  )
  AND (NOT sqlc.arg(suspended)::bool OR is_suspended)
  AND (
    NOT sqlc.arg(breached)::bool
    OR (
      sla_deadline IS NOT NULL
      AND sla_deadline < NOW()
      AND is_suspended = FALSE
      AND status NOT IN ('Solved', 'Client Approved', 'Closed')
    )
  )
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
  AND (sqlc.arg(priority)::text = '' OR priority = sqlc.arg(priority))
  AND (sqlc.arg(category)::text = '' OR category = sqlc.arg(category))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR user_id = sqlc.narg(owner_id))
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'sla' THEN sla_deadline END ASC NULLS LAST,
  CASE WHEN sqlc.arg(sort)::text = 'priority' THEN
    CASE priority
      WHEN 'Critical' THEN 1
      WHEN 'High' THEN 2
      WHEN 'Medium' THEN 3
      WHEN 'Low' THEN 4
      ELSE 5
    END
  END ASC,
  CASE WHEN sqlc.arg(sort)::text = 'updated' THEN updated_at END DESC,
  created_at DESC
LIMIT $1 OFFSET $2;

-- name: GetTicketsForTechnician :many
SELECT * FROM tickets
WHERE deleted_at IS NULL
  AND (
    user_id = $1
    OR assigned_to = $1
    OR (assigned_to IS NULL AND status = 'Open')
  )
  AND (
    sqlc.arg(q)::text = ''
    OR title ILIKE '%' || sqlc.arg(q) || '%'
    OR (
      sqlc.arg(search_description)::bool
      AND (
        ' ' || regexp_replace(lower(description), '[^[:alnum:]]+', ' ', 'g') || ' '
      ) LIKE '% ' || lower(sqlc.arg(q)) || ' %'
    )
  )
  AND (
    sqlc.arg(assigned)::text = 'any'
    OR (sqlc.arg(assigned)::text = 'me' AND assigned_to = sqlc.arg(viewer_id))
    OR (sqlc.arg(assigned)::text = 'none' AND assigned_to IS NULL AND status = 'Open')
    OR (sqlc.arg(assigned)::text = 'user' AND assigned_to = sqlc.arg(assignee_id))
  )
  AND (NOT sqlc.arg(suspended)::bool OR is_suspended)
  AND (
    NOT sqlc.arg(breached)::bool
    OR (
      sla_deadline IS NOT NULL
      AND sla_deadline < NOW()
      AND is_suspended = FALSE
      AND status NOT IN ('Solved', 'Client Approved', 'Closed')
    )
  )
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
  AND (sqlc.arg(priority)::text = '' OR priority = sqlc.arg(priority))
  AND (sqlc.arg(category)::text = '' OR category = sqlc.arg(category))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR user_id = sqlc.narg(owner_id))
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'sla' THEN sla_deadline END ASC NULLS LAST,
  CASE WHEN sqlc.arg(sort)::text = 'priority' THEN
    CASE priority
      WHEN 'Critical' THEN 1
      WHEN 'High' THEN 2
      WHEN 'Medium' THEN 3
      WHEN 'Low' THEN 4
      ELSE 5
    END
  END ASC,
  CASE WHEN sqlc.arg(sort)::text = 'updated' THEN updated_at END DESC,
  created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetDeletedTicketsForUser :many
SELECT tickets.id, tickets.created_at, tickets.updated_at, tickets.title, tickets.description, tickets.status, tickets.user_id, tickets.category, tickets.subcategory, tickets.priority, tickets.sla_deadline, tickets.assigned_to, tickets.is_suspended, tickets.suspended_at, tickets.deleted_at, tickets.deleted_by
FROM tickets
LEFT JOIN users AS owners ON owners.id = tickets.user_id
LEFT JOIN users AS assignees ON assignees.id = tickets.assigned_to
WHERE tickets.user_id = $1 AND tickets.deleted_at IS NOT NULL
  AND (
    sqlc.arg(q)::text = ''
    OR tickets.title ILIKE '%' || sqlc.arg(q) || '%'
    OR owners.email ILIKE '%' || sqlc.arg(q) || '%'
    OR assignees.email ILIKE '%' || sqlc.arg(q) || '%'
    OR tickets.id::text ILIKE '%' || sqlc.arg(q) || '%'
    OR (
      sqlc.arg(search_description)::bool
      AND (
        ' ' || regexp_replace(lower(tickets.description), '[^[:alnum:]]+', ' ', 'g') || ' '
      ) LIKE '% ' || lower(sqlc.arg(q)) || ' %'
    )
  )
  AND (
    sqlc.arg(assigned)::text = 'any'
    OR (sqlc.arg(assigned)::text = 'me' AND tickets.assigned_to = sqlc.arg(viewer_id))
    OR (sqlc.arg(assigned)::text = 'none' AND tickets.assigned_to IS NULL AND tickets.status = 'Open')
    OR (sqlc.arg(assigned)::text = 'user' AND tickets.assigned_to = sqlc.arg(assignee_id))
  )
  AND (NOT sqlc.arg(suspended)::bool OR tickets.is_suspended)
  AND (sqlc.arg(status)::text = '' OR tickets.status = sqlc.arg(status))
  AND (sqlc.arg(priority)::text = '' OR tickets.priority = sqlc.arg(priority))
  AND (sqlc.arg(category)::text = '' OR tickets.category = sqlc.arg(category))
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'purge' THEN tickets.deleted_at END ASC,
  CASE WHEN sqlc.arg(sort)::text = 'priority' THEN
    CASE tickets.priority
      WHEN 'Critical' THEN 1
      WHEN 'High' THEN 2
      WHEN 'Medium' THEN 3
      WHEN 'Low' THEN 4
      ELSE 5
    END
  END ASC,
  tickets.deleted_at DESC
LIMIT $2 OFFSET $3;

-- name: GetAllDeletedTickets :many
SELECT tickets.id, tickets.created_at, tickets.updated_at, tickets.title, tickets.description, tickets.status, tickets.user_id, tickets.category, tickets.subcategory, tickets.priority, tickets.sla_deadline, tickets.assigned_to, tickets.is_suspended, tickets.suspended_at, tickets.deleted_at, tickets.deleted_by
FROM tickets
LEFT JOIN users AS owners ON owners.id = tickets.user_id
LEFT JOIN users AS assignees ON assignees.id = tickets.assigned_to
WHERE tickets.deleted_at IS NOT NULL
  AND (
    sqlc.arg(q)::text = ''
    OR tickets.title ILIKE '%' || sqlc.arg(q) || '%'
    OR owners.email ILIKE '%' || sqlc.arg(q) || '%'
    OR assignees.email ILIKE '%' || sqlc.arg(q) || '%'
    OR tickets.id::text ILIKE '%' || sqlc.arg(q) || '%'
    OR (
      sqlc.arg(search_description)::bool
      AND (
        ' ' || regexp_replace(lower(tickets.description), '[^[:alnum:]]+', ' ', 'g') || ' '
      ) LIKE '% ' || lower(sqlc.arg(q)) || ' %'
    )
  )
  AND (
    sqlc.arg(assigned)::text = 'any'
    OR (sqlc.arg(assigned)::text = 'me' AND tickets.assigned_to = sqlc.arg(viewer_id))
    OR (sqlc.arg(assigned)::text = 'none' AND tickets.assigned_to IS NULL AND tickets.status = 'Open')
    OR (sqlc.arg(assigned)::text = 'user' AND tickets.assigned_to = sqlc.arg(assignee_id))
  )
  AND (NOT sqlc.arg(suspended)::bool OR tickets.is_suspended)
  AND (sqlc.arg(status)::text = '' OR tickets.status = sqlc.arg(status))
  AND (sqlc.arg(priority)::text = '' OR tickets.priority = sqlc.arg(priority))
  AND (sqlc.arg(category)::text = '' OR tickets.category = sqlc.arg(category))
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'purge' THEN tickets.deleted_at END ASC,
  CASE WHEN sqlc.arg(sort)::text = 'priority' THEN
    CASE tickets.priority
      WHEN 'Critical' THEN 1
      WHEN 'High' THEN 2
      WHEN 'Medium' THEN 3
      WHEN 'Low' THEN 4
      ELSE 5
    END
  END ASC,
  tickets.deleted_at DESC
LIMIT $1 OFFSET $2;

-- name: AssignTicket :one
UPDATE tickets 
SET assigned_to = $1, updated_at = NOW() 
WHERE id = $2 AND assigned_to IS NULL AND deleted_at IS NULL
RETURNING *;

-- name: SuspendTicket :one
UPDATE tickets 
SET is_suspended = TRUE, suspended_at = NOW(), updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2 AND is_suspended = FALSE
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL
RETURNING *;

-- name: ResumeTicket :one
-- expected_suspended_at and expected_sla_deadline are the suspended_at and
-- sla_deadline the new sla_deadline was computed from; a concurrent change to
-- either makes the update match no row. Comparing suspended_at alone misses a
-- full suspend and resume in between (suspended_at is NULL again, but the
-- deadline was extended).
UPDATE tickets
SET is_suspended = FALSE,
    sla_deadline = sqlc.arg('sla_deadline'),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg('id') AND assigned_to = sqlc.arg('assigned_to') AND is_suspended = TRUE
  AND suspended_at IS NOT DISTINCT FROM sqlc.narg('expected_suspended_at')::timestamptz
  AND sla_deadline IS NOT DISTINCT FROM sqlc.narg('expected_sla_deadline')::timestamptz
  AND deleted_at IS NULL
RETURNING *;

-- name: UnassignTicketOwner :one
-- expected_suspended_at, expected_sla_deadline: see ResumeTicket.
UPDATE tickets
SET assigned_to = NULL,
    is_suspended = FALSE,
    sla_deadline = sqlc.arg('sla_deadline'),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg('id') AND assigned_to = sqlc.arg('assigned_to')
  AND suspended_at IS NOT DISTINCT FROM sqlc.narg('expected_suspended_at')::timestamptz
  AND sla_deadline IS NOT DISTINCT FROM sqlc.narg('expected_sla_deadline')::timestamptz
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL
RETURNING *;

-- name: UnassignTicketAdmin :one
-- expected_suspended_at, expected_sla_deadline: see ResumeTicket.
UPDATE tickets
SET assigned_to = NULL,
    is_suspended = FALSE,
    sla_deadline = sqlc.arg('sla_deadline'),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg('id')
  AND assigned_to IS NOT NULL
  AND suspended_at IS NOT DISTINCT FROM sqlc.narg('expected_suspended_at')::timestamptz
  AND sla_deadline IS NOT DISTINCT FROM sqlc.narg('expected_sla_deadline')::timestamptz
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL
RETURNING *;

-- name: ForceAssignTicket :one
-- expected_suspended_at, expected_sla_deadline: see ResumeTicket.
UPDATE tickets
SET assigned_to = sqlc.arg('assigned_to'),
    is_suspended = FALSE,
    sla_deadline = sqlc.arg('sla_deadline'),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg('id')
  AND suspended_at IS NOT DISTINCT FROM sqlc.narg('expected_suspended_at')::timestamptz
  AND sla_deadline IS NOT DISTINCT FROM sqlc.narg('expected_sla_deadline')::timestamptz
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL
RETURNING *;

-- name: TransferAssignedTicket :one
-- expected_suspended_at, expected_sla_deadline: see ResumeTicket.
UPDATE tickets
SET assigned_to = sqlc.arg('assigned_to'),
    is_suspended = FALSE,
    sla_deadline = sqlc.arg('sla_deadline'),
    suspended_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg('id') AND assigned_to = sqlc.arg('from_user')
  AND suspended_at IS NOT DISTINCT FROM sqlc.narg('expected_suspended_at')::timestamptz
  AND sla_deadline IS NOT DISTINCT FROM sqlc.narg('expected_sla_deadline')::timestamptz
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL
RETURNING *;

-- name: GetActiveTicketsCount :one
SELECT COUNT(*) 
FROM tickets 
WHERE assigned_to = $1
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL;

-- name: GetTicketById :one
SELECT * FROM tickets WHERE id = $1;

-- name: ListUnassignedActiveTicketsByPriority :many
SELECT * FROM tickets
WHERE priority = $1
  AND assigned_to IS NULL
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL;

-- name: UpdateTicketSLADeadline :exec
-- Same filter as ListUnassignedActiveTicketsByPriority: a ticket claimed or
-- resolved after that list keeps its deadline.
UPDATE tickets
SET sla_deadline = $2,
    updated_at = NOW()
WHERE id = $1
  AND assigned_to IS NULL
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL;

-- name: GetGlobalActiveTicketsCount :one
SELECT COUNT(*) FROM tickets
WHERE status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND deleted_at IS NULL;

-- name: ResolveTicket :one
UPDATE tickets 
SET status = 'Solved', updated_at = NOW() 
WHERE id = $1 AND assigned_to = $2
  AND status NOT IN ('Solved', 'Client Approved', 'Closed')
  AND is_suspended = FALSE
  AND deleted_at IS NULL
RETURNING *;

-- name: ClientApproveTicket :one
UPDATE tickets 
SET status = 'Client Approved', updated_at = NOW() 
WHERE id = $1 AND user_id = $2 AND status = 'Solved' AND deleted_at IS NULL
RETURNING *;

-- name: CloseTicket :one
UPDATE tickets 
SET status = 'Closed', updated_at = NOW() 
WHERE id = $1 AND status = 'Client Approved' AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteTicket :one
UPDATE tickets
SET deleted_at = NOW(),
    deleted_by = $2,
    updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: RestoreTicket :one
UPDATE tickets
SET deleted_at = NULL,
    deleted_by = NULL,
    updated_at = NOW()
WHERE id = $1 AND deleted_at IS NOT NULL
RETURNING *;

-- name: ListExpiredDeletedTickets :many
SELECT * FROM tickets
WHERE deleted_at IS NOT NULL AND deleted_at < $1;

-- name: DeleteTicket :execrows
-- Hard delete only removes a ticket that is already in the trash.
DELETE FROM tickets WHERE id = $1 AND deleted_at IS NOT NULL;
