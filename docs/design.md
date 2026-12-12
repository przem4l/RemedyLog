# Design notes

Three invariants that look easy to “simplify” and should not be.

## SLA remaining business time

Pause does **not** shift `sla_deadline` by wall-clock `NOW() - suspended_at`. The clock is business hours only (default Mon–Fri 09:00–17:00, `Europe/Warsaw`).

On resume, remaining time is the business duration from `suspended_at` to the old deadline; that remainder is added from the resume instant.

```mermaid
flowchart LR
  D[old sla_deadline]
  S[suspended_at]
  R[resumed_at]
  D --> B[BusinessDurationBetween]
  S --> B
  B --> Rem[remaining business time]
  R --> Add[AddBusinessDuration]
  Rem --> Add
  Add --> N[new sla_deadline]
```

Code: `backend-core/internal/sla/business_hours.go` (`ExtendDeadlineAfterPause`). Wired from `backend-core/cmd/api/sla_helpers.go` (`deadlineAfterSuspend` / `extendSLAIfSuspended`) on resume, force-assign, and handover accept.

## Cap + assign in one transaction

Concurrent-ticket caps must not race. Assign, VIP/auto-route create, and handover accept all do:

1. `BEGIN`
2. `SELECT … FROM users WHERE id = $1 FOR UPDATE` (`LockUserForUpdate`)
3. count active tickets vs role cap (`checkUserLimit`)
4. assign / create / transfer
5. `COMMIT`

```mermaid
sequenceDiagram
  participant H as handler
  participant Tx as withTx
  participant U as users FOR UPDATE
  participant C as active count
  participant T as tickets
  H->>Tx: BEGIN
  Tx->>U: lock assignee
  Tx->>C: GetActiveTicketsCount
  alt at cap
    Tx-->>H: rollback UserLimitError
  else under cap
    Tx->>T: assign or create
    Tx-->>H: COMMIT
  end
```

Code: `backend-core/cmd/api/tx.go` (`withTx`; fails closed with `errTxUnavailable` when no transaction runner is configured), `backend-core/cmd/api/limits.go` (`lockAndCheckUserLimit`), `backend-core/sql/queries/users.sql`. Callers: claim/force-assign and auto-route create in `handler_tickets.go` (assignee chosen by `selectAutoAssignee` in `ticket_routing.go`); handover accept / admin accept / reassign in `handler_handovers.go` (`forceAssignHandoverTicket`).

## Refresh rotation and reuse

Refresh tokens rotate: a successful refresh **claims** the presented token (sets `revoked_at` only if it is still unrevoked and unexpired) and issues a new pair.

If `ClaimRefreshToken` matches nothing, the handler loads the row. A **already revoked** token is reuse: every unrevoked refresh for that user is revoked, then 401.

```mermaid
flowchart TD
  A[POST /api/refresh] --> B[ClaimRefreshToken]
  B -->|row| C[issue new access + refresh]
  B -->|no row| D[GetRefreshToken]
  D -->|revoked_at set| E[RevokeAllRefreshTokensForUser]
  E --> F[401 reuse]
  D -->|expired or missing| G[401]
```

Code: `backend-core/sql/queries/refresh_tokens.sql` (`ClaimRefreshToken`, `RevokeAllRefreshTokensForUser`); `backend-core/cmd/api/handler_auth.go` (`handlerRefresh`).
