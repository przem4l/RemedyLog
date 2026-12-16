# Design notes

Three invariants that look easy to “simplify” and should not be.

## SLA remaining business time

Pause does **not** shift `sla_deadline` by wall-clock `NOW() - suspended_at`. The clock is business hours only (default Mon–Fri 09:00–17:00, `Europe/Warsaw`).

On resume, remaining time is the business duration from `suspended_at` to the old deadline; that remainder is added from the resume instant. If the result is before the old deadline, the old deadline stays: a pause never moves the deadline earlier. That happens when the old deadline is outside business hours, for example a pause at Fri 20:00 with the deadline at Sat 00:00 and a resume at Fri 21:00 (no business time is left, so the remainder would end at the resume instant). The business time between the two candidates is zero, so the remainder is still preserved.

Business days are found by calendar date, not by adding 24 hours, so an opening time near midnight works on the 23- and 25-hour days of a DST change.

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
  Add --> M[max with old sla_deadline]
  D --> M
  M --> N[new sla_deadline]
```

Code: `backend-core/internal/sla/business_hours.go` (`ExtendDeadlineAfterPause`). Wired from `backend-core/cmd/api/sla_helpers.go` (`deadlineAfterSuspend`) on resume, unassign, force-assign, handover accept, and restore-unassigned. Each of those `UPDATE`s also compares `suspended_at` and `sla_deadline` with the values the new deadline was computed from (`expected_suspended_at`, `expected_sla_deadline`, both `IS NOT DISTINCT FROM`), so a concurrent change makes it match no row (409) instead of writing a stale deadline. `suspended_at` alone is not enough: a suspend and a resume that both finish between the read and the update leave it NULL again, while the deadline was extended. Comparing `sla_deadline` also catches an SLA policy change that rewrote the deadline of an unassigned ticket. The policy change only rewrites tickets that are still unassigned and non-terminal: `UpdateTicketSLADeadline` repeats the filter of the list it follows, so a ticket claimed or resolved after the list keeps its deadline (`cmd/api/sla_recalc_race_pg_test.go`, `TestSLAPolicyChangeSkipsTicketsChangedAfterListPG`).

Tests: `internal/sla/business_hours_property_test.go` (seeded property tests against a calendar-date oracle: business hours in `Europe/Warsaw` and `America/New_York` across their DST changes, in `Asia/Kolkata` (a fixed +05:30 offset, no DST) and in `UTC`; input instants include sub-minute times and times expressed in another zone than the business hours), `internal/database/guards_integration_test.go` (`TestSuspendedAtCompareAndSet`), `cmd/api/cas_sla_deadline_pg_test.go` (a suspend and resume committed between each handler's read and its update), `cmd/api/resume_business_time_pg_test.go` (`TestPauseExtendsDeadlineInBusinessTimePG`: resume, unassign, force-assign, handover accept, and restore-unassigned of a suspended ticket store the resume instant plus the business time left at suspension, not the old deadline shifted by the wall-clock pause).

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
    Tx-->>H: rollback, 409 (claim, force-assign, handover)
    Note over H: auto-route, restore: continue unassigned
  else under cap
    Tx->>T: assign or create
    Tx-->>H: COMMIT
  end
```

Code: `backend-core/cmd/api/tx.go` (`withTx`; fails closed with `errTxUnavailable` when no transaction runner is configured), `backend-core/cmd/api/limits.go` (`lockAndCheckUserLimit`), `backend-core/sql/queries/users.sql`. Callers: claim/force-assign and auto-route create in `handler_tickets.go` (assignee chosen by `selectAutoAssignee` in `ticket_routing.go`; an at-cap or non-staff candidate falls through to unassigned); handover accept / admin accept / reassign in `handler_handovers.go` (`forceAssignHandoverTicket`); restore in `handler_tickets_trash.go` (`restoreTicketTx`: an assignee at cap or no longer staff gets the ticket back unassigned). Role demotion to `client` in `handler_user.go` takes the same user lock, so it cannot race an assignment, and is refused (409) while the user has active tickets. A cap failure is 409 on claim, force-assign, and handover accept; auto-route create tries the next candidate and otherwise creates the ticket unassigned; restore brings the ticket back unassigned. Losing the `assigned_to IS NULL` race on claim stays 403. A staff role with no `role_settings` row is a configuration fault: `checkUserLimit` returns `errRoleLimitMissing` (it does not wrap `sql.ErrNoRows`, which the assign handlers read as a lost race), and every assign path answers 500.

Tests: `cmd/api/invariant_cap_assign_pg_test.go` (`TestInvariantClaimRaceOneWinnerPG`: N concurrent claims of one ticket, exactly one 200 and the rest 403; `TestInvariantCapHoldsUnderConcurrentAssignPG`: concurrent claims and force-assigns to one technician give exactly cap successes and never overshoot), `cmd/api/invariant_role_limit_missing_pg_test.go` (`TestInvariantMissingRoleLimitIsServerErrorPG`, claim and force-assign).

## Refresh rotation and reuse

Refresh tokens rotate. Only the SHA-256 hex of a refresh token is stored (`refresh_tokens.token_hash`, migration `023`, same `auth.HashOpaqueToken` as reset tokens); the raw value exists only in the response body and the `Authorization` header.

A successful refresh **claims** the presented token (sets `revoked_at` only if it is still unrevoked and unexpired) and stores the new one in **one transaction**. If anything after the claim fails, the claim rolls back and the same token still works on retry, so a transient error is not mistaken for reuse.

Before the claim, the transaction reads the stored row to find the user and locks the user row (`LockUserForUpdate`). A password change takes the same lock first, so a refresh and a password change for one user never interleave: either the refresh commits first and the change then deletes its new refresh token, or the change commits first and the claim finds no token (plain 401, not reuse). The new access token carries the user's `token_version` read under that lock (claim `tv`).

An unknown token (no row at the first read) is 401 at once. If `ClaimRefreshToken` matches nothing, the claim transaction rolls back and a second transaction classifies the token (`respondUnclaimableRefresh`). It reads the row, and for an **already revoked** token (reuse) locks the user row (same order as refresh and password change), reads the row again, revokes every unrevoked refresh token of that user, and increments `users.token_version` (`BumpUserTokenVersion`), which ends every access token of the user, including the one the legitimate rotation just issued. Then 401. The second read matters when a password change commits between the first read and the lock: it has deleted the token, which is then unknown (plain 401) and does not end the session the change created. If the revoke or the bump fails, both roll back and the answer is 500, never a 401 that would claim a revocation that did not happen. Other database errors are 500 as well; the SPA clears its session and signs the user out only on 401, at startup and mid-session alike.

```mermaid
flowchart TD
  A[POST /api/refresh] --> Tx[BEGIN]
  Tx --> L[GetRefreshToken by hash, LockUserForUpdate]
  L -->|no row| G
  L --> B[ClaimRefreshToken by hash]
  B -->|row| C[CreateRefreshToken new hash + sign access with tv]
  C --> K[COMMIT, 200]
  B -->|no row| R[ROLLBACK]
  R --> D[BEGIN, GetRefreshToken by hash]
  D -->|revoked_at set| M[LockUserForUpdate, GetRefreshToken again]
  M -->|row| E[RevokeAllRefreshTokensForUser + BumpUserTokenVersion]
  M -->|deleted by a password change| G
  E -->|ok| F[COMMIT, 401 reuse]
  E -->|error| X[ROLLBACK, 500]
  D -->|expired or missing| G[401]
  D -->|DB error| X
  M -->|DB error| X
  B -->|DB error| X
  C -->|DB error| X
```

**Parallel presentations of one token.** Requests that present the same refresh token at once serialize on the user row lock. One claims it (200); each other one then finds it revoked, which is reuse (401), and that also ends the session the winner just received. There is no grace window, so a client must not refresh in parallel. The SPA single-flights refresh per tab (`refreshInFlight` in `frontend/src/api/client.ts`, one client per `AuthProvider`). A duplicated browser tab gets a copy of `sessionStorage` and so the same refresh token; the second tab to refresh ends both sessions. Tests: `cmd/api/invariant_refresh_reuse_pg_test.go` (`TestInvariantRefreshReuseSequencePG`, `TestInvariantConcurrentRefreshSameTokenPG`).

Code: `backend-core/sql/queries/refresh_tokens.sql` (`ClaimRefreshToken`, `RevokeAllRefreshTokensForUser`, `DeleteRefreshTokensForUser`), `users.sql` (`BumpUserTokenVersion`); `backend-core/cmd/api/handler_auth.go` (`handlerLogin`, `handlerRefresh`, `respondUnclaimableRefresh`, `replacePasswordTx`).

**Lock order.** Every path that writes credentials or sessions locks the `users` row first, then touches `password_reset_tokens` and `refresh_tokens`: refresh, reuse handling, login, password reset (which reads the token's owner without a lock, locks the user, then consumes the token), the first-login change, and the forgot-password token write. So two of them for one user serialize on the user row and cannot deadlock.

**Login.** bcrypt runs on a row read without a lock (it takes about 70 ms and must not hold the lock). The session is then created in one transaction that locks the user row and checks that the hash bcrypt verified and the `token_version` are still the stored ones. A password reset or a reuse revocation that committed in between gets the same 401 as a wrong password, so a login that started with the old password cannot add a refresh token after the reset deleted them or after reuse revoked them. `requires_password_change` is read from the locked row (403). The first-login change does the same check on the hash under the lock: a reset that committed after the old password was checked wins, and the change is 401 and writes nothing.

Password reset and the first-login password change use the same pattern: after bcrypt, one transaction locks the user, consumes the reset token (reset only), updates the password and increments `users.token_version`, deletes the user's unused reset links (a link mailed before the change stops working), **deletes** every refresh token of the user, and stores the new one; the new access token carries the new version. Forgot-password replaces the user's unused reset links and stores the new one in one transaction, so a failed write keeps the previous link. The old refresh tokens are deleted rather than revoked so that a device still holding one gets a plain 401 (unknown token) instead of triggering reuse detection, which would end the session the change just created. Reuse detection still applies to every token issued after the change. `middlewareAuth` answers 401 for an access token whose `tv` differs from `users.token_version`, so access tokens issued before the change stop working at once. A token without `tv` (issued before migration `024`) counts as version 0.
