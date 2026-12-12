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

Code: `backend-core/internal/sla/business_hours.go` (`ExtendDeadlineAfterPause`). Wired from `backend-core/cmd/api/sla_helpers.go` (`deadlineAfterSuspend`) on resume, unassign, force-assign, handover accept, and restore-unassigned. Each of those `UPDATE`s also compares `suspended_at` with the value the new deadline was computed from (`expected_suspended_at`), so a concurrent suspend or resume makes it match no row (409) instead of writing a stale deadline.

## Cap + assign in one transaction

Concurrent-ticket caps must not race. Assign, force-assign, VIP/auto-route create, handover accept, and restore from trash all do:

1. `BEGIN`
2. `SELECT … FROM users WHERE id = $1 FOR UPDATE` (`LockUserForUpdate`)
3. check the **locked** row's role is staff, then count active tickets vs role cap (`checkUserLimit`)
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
  alt at cap or not staff
    Tx-->>H: rollback, 409
  else under cap
    Tx->>T: assign or create
    Tx-->>H: COMMIT
  end
```

Code: `backend-core/cmd/api/tx.go` (`withTx`; fails closed with `errTxUnavailable` when no transaction runner is configured), `backend-core/cmd/api/limits.go` (`lockAndCheckUserLimit`), `backend-core/sql/queries/users.sql`. Callers: claim/force-assign and auto-route create in `handler_tickets.go` (assignee chosen by `selectAutoAssignee` in `ticket_routing.go`; an at-cap or non-staff candidate falls through to unassigned); handover accept / admin accept / reassign in `handler_handovers.go` (`forceAssignHandoverTicket`); restore in `handler_tickets_trash.go` (`restoreTicketTx`: an assignee at cap or no longer staff gets the ticket back unassigned). Role demotion to `client` in `handler_user.go` takes the same user lock, so it cannot race an assignment, and is refused (409) while the user has active tickets. A cap failure is 409 on every path; losing the `assigned_to IS NULL` race on claim stays 403.

## Refresh rotation and reuse

Refresh tokens rotate. Only the SHA-256 hex of a refresh token is stored (`refresh_tokens.token_hash`, migration `023`, same `auth.HashOpaqueToken` as reset tokens); the raw value exists only in the response body and the `Authorization` header.

A successful refresh **claims** the presented token (sets `revoked_at` only if it is still unrevoked and unexpired) and stores the new one in **one transaction**. If anything after the claim fails, the claim rolls back and the same token still works on retry, so a transient error is not mistaken for reuse.

If `ClaimRefreshToken` matches nothing, the handler loads the row. An **already revoked** token is reuse: every unrevoked refresh for that user is revoked, then 401. If that revoke fails, the answer is 500, never a 401 that would claim a revoke that did not happen. Other database errors are 500 as well; the SPA clears its session only on 401.

```mermaid
flowchart TD
  A[POST /api/refresh] --> Tx[BEGIN]
  Tx --> B[ClaimRefreshToken by hash]
  B -->|row| C[CreateRefreshToken new hash + sign access]
  C --> K[COMMIT, 200]
  B -->|no row| R[ROLLBACK]
  R --> D[GetRefreshToken by hash]
  D -->|revoked_at set| E[RevokeAllRefreshTokensForUser]
  E -->|ok| F[401 reuse]
  E -->|error| X[500]
  D -->|expired or missing| G[401]
  B -->|DB error| X
  C -->|DB error| X
```

Code: `backend-core/sql/queries/refresh_tokens.sql` (`ClaimRefreshToken`, `RevokeAllRefreshTokensForUser`); `backend-core/cmd/api/handler_auth.go` (`handlerRefresh`, `respondUnclaimableRefresh`).

Password reset and the first-login password change use the same pattern: after bcrypt, one transaction consumes the reset token (reset only), updates the password, revokes every refresh token, and stores the new one.
