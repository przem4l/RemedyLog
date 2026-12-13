# Architecture

This document describes how RemedyLog is built: processes, deployment, code layout, data model, ticket lifecycle, key request flows, and the trade-offs behind them. Three invariants (business-hours SLA, cap+assign under `FOR UPDATE`, refresh-token reuse) are specified in [`design.md`](design.md) and are only referenced here.

Paths are relative to the repository root. Go paths are under `backend-core/` unless stated otherwise.

## 1. Overview

| Component | Tech | Port | Responsibility |
| --- | --- | --- | --- |
| Frontend | React 19, Vite 7, react-router 7, plain CSS; nginx in the image | `8080` in the container (Compose host `8081`), Vite dev `5173` | SPA: queue, ticket page, trash, analytics, settings, account |
| API | Go 1.26, stdlib `net/http`, sqlc, `lib/pq` | `8080` | Auth, RBAC, ticket lifecycle, routing, SLA, workload caps, attachments, mail, metrics |
| ML | Python, FastAPI, scikit-learn (TF-IDF + Multinomial Naive Bayes) | `8000` | Category/subcategory suggestion only |
| Database | PostgreSQL 15, Goose migrations | `5432` (Compose host `5433`) | All state, including refresh tokens and settings |
| Attachment store | Local directory `./uploads` or S3-compatible (SeaweedFS) | S3 `8333` | Attachment bytes behind `internal/blob.Store` |
| Mail | SMTP (Mailpit in Compose) | SMTP `1025`, UI `8025` | Password reset and ticket notices, best-effort |
| Tracing | OpenTelemetry OTLP gRPC to Jaeger | `4317` (OTLP), `16686` (UI) | API and ML spans |
| Metrics | Prometheus, Grafana (Compose only) | `9090`, `3000` | Scrape `/metrics` on API and ML; dashboard |

## 2. System context

```mermaid
flowchart LR
  Client(["Client user"]) --> SPA
  Staff(["Staff: junior, mid, senior, admin"]) --> SPA
  SPA["React SPA"] -->|"JSON over /api, Bearer JWT"| API["Go API"]
  API --> PG[("PostgreSQL")]
  API -->|"POST /api/ml/categorize, suggest only"| ML["Python ML, TF-IDF + NB"]
  API -->|"SMTP, optional, best-effort"| SMTP[("SMTP or Mailpit")]
  API -->|"attachment bytes"| Store[("uploads dir or S3")]
  API -->|"OTLP"| Jaeger
  ML -->|"OTLP"| Jaeger
  Prom["Prometheus"] -->|"scrape /metrics"| API
  Prom -->|"scrape /metrics"| ML
```

## 3. Runtime topology

### 3.1 Docker Compose

Source: `docker-compose.yml`, `docker-compose.seaweed.yml`, `prometheus.yml`.

```mermaid
flowchart TB
  B["Browser"]
  B -->|"host 8081"| FE["frontend: nginx 8080"]
  B -->|"host 8080, CORS"| API["backend: 8080"]
  B -->|"host 8025"| MP["mailpit UI 8025"]
  B -->|"host 3000"| GF["grafana"]
  B -->|"host 9090"| PR["prometheus"]
  B -->|"host 16686"| JG["jaeger"]
  MIG["migrate: goose up, one-shot"] --> DB["db: postgres 15, host 5433"]
  API --> DB
  API -->|"ml:8000, no host port"| ML["ml"]
  API -->|"mailpit:1025, internal"| MP
  API -->|"jaeger:4317"| JG
  ML -->|"jaeger:4317"| JG
  API -.->|"profile seaweed, 8333"| SW["seaweed"]
  PR --> API
  PR --> ML
  GF --> PR
```

| Service | Host port | Notes |
| --- | --- | --- |
| `db` | `5433` | Volume `remedylog_db_data` |
| `migrate` | none | `goose -dir /app/sql/schema postgres ... up`; backend waits for `service_completed_successfully` |
| `backend` | `8080` | `.env` plus overrides; `SEED_DEMO=1`; `SMTP_HOST=mailpit` |
| `ml` | none | `expose: 8000` only |
| `frontend` | `8081` | Built with `VITE_API_URL=http://localhost:8080`, so the browser calls the API cross-origin |
| `mailpit` | `8025` | SMTP `1025` internal only |
| `jaeger` | `16686`, `4317`, `4318` | All-in-one |
| `prometheus` | `9090` | Scrapes `backend:8080` and `ml:8000` every 15 s |
| `grafana` | `3000` | Provisioned datasource and dashboard from `grafana/` |
| `seaweed` | `8333` | Profile `seaweed`; the overlay `docker-compose.seaweed.yml` sets `S3_*` on the backend |

### 3.2 Kubernetes

Source: `k8s/`. Namespace `remedylog`. Requires Gateway API (Envoy Gateway) and a CNI that enforces NetworkPolicy.

```mermaid
flowchart TB
  GW["Gateway remedylog-gateway, HTTP 80"] --> RT["HTTPRoute backend-httproute"]
  RT -->|"PathPrefix /api"| BS["backend-service 8080"]
  RT -->|"PathPrefix /"| FS["frontend-service 8080"]
  BS --> BD["backend-deployment: replicas 2, HPA 2-3, PDB minAvailable 1"]
  FS --> FD["frontend-deployment: replicas 1"]
  BD --> DBS["db-service 5432"]
  DBS --> DB[("StatefulSet db, PVC template db-data")]
  BD --> MLS["ml-service 8000"]
  MLS --> MLD["ml-deployment: replicas 2, HPA 2-4, PDB minAvailable 1"]
  BD -->|"S3 8333"| SWS["seaweed-service"]
  SWS --> SW["Deployment seaweed, PVC seaweed-data-pvc"]
  BD -->|"OTLP 4317"| JG["Deployment and Service jaeger"]
  MLD -->|"OTLP 4317"| JG
  BD -.->|"mounts /app/uploads"| UP[("backend-uploads-pvc, RWO")]
  MJ["Job db-migrate: goose"] --> DBS
  CJ["CronJob db-backup: 02:00 UTC, pg_dump"] --> DBS
  CJ --> BK[("db-backup-pvc, keeps 7 dumps")]
```

| Object | File | Notes |
| --- | --- | --- |
| `GatewayClass`, `Gateway` | `gateway.yaml` | Envoy controller, one HTTP listener on 80 |
| `HTTPRoute` | `httproute.yaml` | `/api` to backend, `/` to frontend. `/metrics` and `/debug/pprof/` fall under `/` and reach nginx, so they are not exposed outside the cluster |
| `ConfigMap remedylog-configmap` | `configmap.yaml` | `ENV=production`, `CORS_ORIGIN`, `ML_URL`, OTLP endpoint, `SEED_DEMO=0`; no `SMTP_HOST` |
| `Secret remedylog-secrets` | `secrets.example.yaml` | `DATABASE_URL`, `JWT_SECRET`, Postgres login, optional bootstrap admin and `S3_*` |
| `backend-deployment` | `backend-deployment.yaml` | RollingUpdate `maxUnavailable: 0`; liveness and readiness both `GET /api/healthz` |
| `db` StatefulSet | `db-statefulset.yaml` | 1 replica, PVC `db-data-db-0` |
| `db-migrate` Job | `migrate-job.yaml` | Runs Goose from the backend image; re-create the Job after a schema change |
| `db-backup` CronJob | `db-backup.yaml` | Plain SQL dump to `db-backup-pvc`, deletes all but the newest 7 |
| `seaweed` | `seaweed.yaml` | Deployment (1 replica), Service, PVC, S3 identity ConfigMap |

NetworkPolicy (`networkpolicy.yaml`):

| Policy | Effect |
| --- | --- |
| `default-deny` | All pods: deny ingress and egress except DNS (53 UDP/TCP) |
| `backend-ingress`, `frontend-ingress` | 8080 only from namespace `envoy-gateway-system` |
| `backend-egress` | To `db:5432`, `ml:8000`, `jaeger:4317/4318`, `seaweed:8333` |
| `ml-ingress`, `ml-egress` | In from backend on 8000; out to jaeger only |
| `db-ingress` | 5432 from `app: backend`, `app: migrate`, `app: backup` |
| `migrate-egress`, `backup-egress` | To db 5432 only |
| `seaweed-ingress` | 8333 from backend only |
| `jaeger-ingress` | 4317/4318 from backend and ml |

There is no backend egress rule for SMTP, and nothing in `k8s/` scrapes `/metrics`.

## 4. Backend structure

### 4.1 Go packages

From `GOTOOLCHAIN=go1.26.0 go list -f '{{.ImportPath}}: {{.Imports}}' ./...`:

```mermaid
flowchart LR
  main["cmd/api, package main"] --> auth["internal/auth"]
  main --> blob["internal/blob"]
  main --> build["internal/build"]
  main --> db["internal/database, sqlc and gomock"]
  main --> ml["internal/mlclient"]
  main --> rid["internal/requestid"]
  main --> sla["internal/sla"]
  ml --> rid
```

| Package | Contents |
| --- | --- |
| `internal/auth` | HS256 JWT make/validate, bearer header parsing, opaque refresh token generation, SHA-256 token hashing, password policy |
| `internal/blob` | `Store` interface (`Put`, `Open`, `Delete`), `DirStore`, `S3Store`, `ConfigFromEnv`/`NewStore` (S3 when `S3_BUCKET` is set) |
| `internal/build` | `GitSHA`, `BuildTime` set by linker flags |
| `internal/database` | sqlc output (`Querier`, `Queries`, models), `mock_querier.go` from mockgen, Testcontainers integration test |
| `internal/mlclient` | `MLClient` interface and HTTP client for the ML service; propagates `X-Request-ID` and W3C trace context |
| `internal/requestid` | Request ID context key and header name |
| `internal/sla` | Business-hours math: `AddBusinessDuration`, `BusinessDurationBetween`, `ExtendDeadlineAfterPause`, `ParseConfig` |

The graph is acyclic. No `internal/*` package imports `cmd/api`; the only internal-to-internal edge is `mlclient -> requestid`.

### 4.2 `cmd/api` by concern

All files are `package main` and share `apiConfig` (`main.go`), which holds `DB database.Querier`, `MLClient`, `sqlDB` (pinger), `runTx`, logger, config strings, `Mailer`, `Blobs`, the auth rate limiter, and Prometheus collectors.

| Concern | Files | Key symbols |
| --- | --- | --- |
| Startup and routing | `main.go` | `run`, `validateJWTSecret`, `validateCORSOrigin`, `SetupRouter`, `handlerReadiness` |
| Transactions | `tx.go` | `txRunner`, `sqlTxRunner`, `withTx`, `errTxUnavailable` |
| Middleware | `middleware_auth.go`, `middleware_cors.go`, `middleware_logger.go`, `middleware_metrics.go`, `middleware_rate_limit.go` | `middlewareAuth`, `middlewareRequireRole`, ticket predicates, `middlewareRequestID`, `middlewareLogger`, `middlewareMetrics`, `middlewareAuthRateLimit` |
| Auth and users | `handler_auth.go`, `handler_user.go`, `bootstrap.go` | login, refresh, revoke, change/forgot/reset password, `issueTokens`/`issueTokensWith`, `goBackground` (forgot-password work after the response), user CRUD, `bootstrapAdmin` |
| Ticket create and lifecycle | `handler_tickets.go` | create, get, assign, unassign, suspend, resume, force-assign, resolve, client approve, close, suggest category |
| Ticket list | `handler_tickets_list.go` | `handlerTicketsGet`, `parseTicketListQuery` (search, queue filter, sort, facets, paging) |
| Trash | `handler_tickets_trash.go`, `trash_purge.go` | trash, trash list, restore, permanent delete, `hardDeleteTicket`, `runTrashPurgeLoop` (hourly, 30-day retention) |
| Ticket domain helpers | `ticket_status.go`, `ticket_routing.go`, `ticket_catalog.go`, `limits.go`, `sla_helpers.go` | status/priority/handover constants, `isTerminalTicketStatus`, `selectAutoAssignee`, the category/subcategory catalog checked on create, `checkUserLimit`, `lockAndCheckUserLimit` (staff role and cap on the locked row), `computeSLADeadline`, `deadlineAfterSuspend` |
| Handovers | `handler_handovers.go` | create, pending, respond, admin resolve (cancel, accept, reassign), `forceAssignHandoverTicket` |
| Thread | `handler_comments.go`, `handler_attachments.go`, `handler_audit_logs.go` | comments, image attachments through `blob.Store`, audit log read |
| Settings | `handler_settings.go`, `handler_sla.go`, `handler_role_limits.go`, `handler_routing.go`, `handler_vip_routing.go` | global and business-hours settings, SLA hours (recomputes deadlines of unassigned active tickets in one tx), role caps, routing rules, VIP mappings |
| Analytics | `handler_analytics.go`, `analytics_range.go` | overview, technician stats, date ranges and buckets |
| Side effects | `audit.go`, `mailer.go` | `audit` (log-and-continue), `smtpMailer`, `notifyAssigned`, `notifyComment`, `sendPasswordResetMail` |
| Observability | `metrics.go`, `tracing.go` | `initMetrics`, `initTracing` |
| Transport helpers | `json.go`, `models.go` | `respondWithError` (`{"error": msg}`), `decodeJSONBody` (1 MiB, unknown fields rejected), DTOs and converters |
| Demo data | `seed.go` | `seedDemo`, a no-op with a warning when `ENV=production` |

Handler tests use `database.MockQuerier` and `passthroughTx` (`tx_test.go`). Tests that prove a transaction boundary use `countingTx` (`handler_tickets_test.go`), which runs `fn` against a separate tx `Querier` and counts the calls. `e2e_test.go` and the `*_pg_test.go` files run against Postgres via Testcontainers with `runTx: sqlTxRunner(db)`; `pg_env_test.go` wires the full router with real JWTs, and the lock-race tests hold a user row lock from a second transaction. `internal/database/guards_integration_test.go` executes the `WHERE` guards of the state-machine queries.

### 4.3 Startup and request pipeline

`run()` in `main.go`, in order: load `.env` then `../.env` with `godotenv.Load`, which stops at the first missing file (so `../.env` is read only when `./.env` exists), read `ENV`, build the logger, init tracing, require `PORT`, `DB_URL`, `ML_URL`, validate `JWT_SECRET` and `CORS_ORIGIN`, build the SMTP mailer if `SMTP_HOST` is set, open and ping Postgres (max 25 open conns), build the blob store, set `runTx: sqlTxRunner(db)`, seed the active-tickets gauge, run `seedDemo` if `SEED_DEMO` is truthy, run `bootstrapAdmin`, start the HTTP server and `runTrashPurgeLoop`, and shut down on SIGINT/SIGTERM with a 5 s deadline. After a clean `server.Shutdown` it waits, within the same deadline, for background jobs started by `goBackground` before the database closes.

Middleware order, outermost first, from the return of `SetupRouter`:

```text
otelhttp.NewHandler("remedylog-api")
  -> middlewareCors          (answers OPTIONS with 204)
    -> middlewareRequestID   (reuses or generates X-Request-ID, echoes it)
      -> middlewareMetrics   (http_requests_total, http_request_duration_seconds; UUIDs in paths become {id})
        -> middlewareLogger  (one line per request: 5xx at Error, 4xx at Debug, others at Info)
          -> http.ServeMux   (Go 1.22+ method and path patterns)
            -> per route: middlewareAuthRateLimit | middlewareAuth | middlewareRequireRole(min)
```

Server timeouts: read header 10 s, read 30 s, write 30 s, idle 120 s. Handlers use a 5 s context (10 s for SLA updates).

### 4.4 Auth model

| Element | Implementation |
| --- | --- |
| Access token | HS256 JWT, `sub` = user ID, 1 h (`issueTokens`). `middlewareAuth` validates it and loads the user row on every request |
| Refresh token | Opaque random string, 60 days; only its SHA-256 hex is stored (`refresh_tokens.token_hash`). `/api/refresh` claims it with a compare-and-set and stores the new one in the same transaction; a revoked token presented again revokes all of the user's tokens. Database errors are 500, not 401. See [`design.md`](design.md#refresh-rotation-and-reuse) |
| Rate limit | `middlewareAuthRateLimit` on login, refresh, revoke, change-password, forgot-password, reset-password: 0.2 req/s, burst 5, per `RemoteAddr` host, per process |
| Password reset | Token stored as SHA-256; `/forgot-password` always returns the same 200 and never returns the token. For a known email the token write and the mail run after the response (`goBackground`), so known and unknown emails take the same response path. Reset and first-login change write the password, revoke sessions, and store the new refresh token in one transaction |
| Roles | `getRoleLevel`: client 10, junior 20, mid 30, senior 40, admin 50; unknown role 0 |
| Route gate | `middlewareRequireRole(min, h)` = `middlewareAuth` plus `level >= getRoleLevel(min)`, else 403 |
| Production guards | `ENV=production`: `JWT_SECRET` at least 32 bytes, `CORS_ORIGIN` set and not `*`, `SEED_DEMO` ignored with a warning |

Ticket predicates (`middleware_auth.go`):

| Predicate | True when | Used by |
| --- | --- | --- |
| `hasTicketAccess` | Level >= junior and ticket not trashed, or `canWorkTicket` | `ticketVisible` |
| `canWorkTicket` | Level >= senior, or creator, or assignee | `loadActiveTicketWithAccess`: post comment, upload attachment (403 when false) |
| `canDeleteTicket` | Creator, or level >= senior | trash, restore, permanent delete; trashed ticket visible only if true (else 404) |
| `ticketVisible` | `hasTicketAccess`, and for a trashed ticket also `canDeleteTicket` | `loadTicketWithAccess` (get ticket, comments, attachments, audit log, and through `loadActiveTicketWithAccess` the thread writes) and the attachment download answer 404 for an invisible ticket with the same body as for a missing one. `loadVisibleTicket`: every lifecycle, trash, and handover-create handler answers 404 for an invisible ticket exactly as for a missing one, then 403 for a visible ticket the caller may not change, then 409 for a failed state precondition |
| `isStaffRole` | Level >= junior | assignee validation (routing and VIP rules, force-assign, handover target) and the locked-row check in `lockAndCheckUserLimit` |

| Action | client | junior / mid | senior | admin |
| --- | --- | --- | --- | --- |
| Read live ticket | own only | any | any | any |
| Comment, attach | own | own or assigned | any | any |
| Claim (`assign`) an unassigned ticket, to self | no (route needs junior) | yes | yes | yes |
| Suspend, resume (SQL: `assigned_to` = caller) | no (route needs junior) | own assigned only | own assigned only | own assigned only |
| Unassign | no (route needs junior) | own assigned only (`UnassignTicketOwner`) | any assigned (`UnassignTicketAdmin`) | any assigned |
| Force-assign, close (close needs `Client Approved`) | no | no | yes | yes |
| Resolve, request handover (`assigned_to` = caller) | no (route needs junior) | assignee only | assignee only | assignee only |
| Client approve (SQL: `user_id` = caller) | creator only | creator only | creator only | creator only |
| Trash, restore, permanent delete | own | own | any | any |
| Analytics overview, settings, SLA, routing rules write | no | no | yes | yes |
| Create users, change roles, VIP mappings (read and write), role limits write | no | no | no | yes |

The SPA mirrors these rules (`frontend/src/rbac.ts`, `tickets/access.ts`, `tickets/actions.ts`) to hide controls. The API is the only enforcement point.

### 4.5 Endpoint access matrix

Every route in `SetupRouter`. "Gate" is the route wrapper: `public` (no JWT), `auth` (`middlewareAuth`, any role), or the minimum role of `middlewareRequireRole`. Without a valid JWT every non-public route answers 401; below the minimum role, 403. "Invisible" means `ticketVisible` is false. `TestRBACMatrixPG` (`cmd/api/rbac_matrix_pg_test.go`, rows in `rbac_matrix_rows_test.go`) pins these rules on Postgres, and `TestRBACMatrixCoversEveryRoute` parses `main.go` and fails when a route has no row or lacks its gate rows. JSON bodies are decoded with unknown fields rejected (400), so fields such as `user_id`, `role`, `assigned_to`, `status`, or `deleted_at` cannot be set where the handler does not read them.

| Route | Gate | Object-level rule | Invisible or foreign object |
| --- | --- | --- | --- |
| `GET /metrics` | public | none (exposure is roadmap stage 3e) | - |
| `GET /debug/pprof/`, `GET /debug/pprof/profile` | senior | none | - |
| `GET /api/healthz`, `GET /api/password-policy` | public | none | - |
| `POST /api/login`, `/api/refresh`, `/api/revoke` | public, rate-limited | credentials or refresh token in the request | refresh/revoke without a token: 400 |
| `POST /api/users/change-password` | public, rate-limited | email and old password in the body | wrong email or wrong old password: 401, same message for both |
| `POST /api/users/forgot-password` | public, rate-limited | 200 for any non-empty email, known or not; the body never carries the token (it is mailed); empty email or malformed JSON: 400 | unknown email: 200, same as known |
| `POST /api/users/reset-password` | public, rate-limited | the reset token in the body is the only credential; it is consumed once | unknown, expired, or already used token: 400 `This reset link is invalid or has expired.` |
| `POST /api/users` | admin | role in the body must be valid | - |
| `GET /api/users` | auth | the caller only; JSON has `id`, `created_at`, `updated_at`, `email`, `role` | - |
| `GET /api/users/list` | junior | all users, same fields | - |
| `PUT /api/users/{id}/role` | admin | own ID refused (403), so no route changes the caller's own role | missing user: 404 |
| `POST /api/tickets` | auth | `user_id` is the caller; the assignee comes only from VIP routing or routing rules | - |
| `GET /api/tickets` | auth | client: `user_id` = caller. junior/mid: own, assigned to caller, or unassigned Open. senior+: all. All: not trashed. `user_id=` and `assigned=<id>` filters need senior (else 403); `assigned=none` needs junior (else 400) | not listed |
| `GET /api/trash` | auth | senior+: all trashed; others: trashed tickets they created. Same filter gates as `GET /api/tickets` (`parseTicketListQuery`): `user_id=` and `assigned=<id>` need senior (else 403); `assigned=none` needs junior (else 400) | not listed |
| `GET /api/tickets/{id}`, `.../comments`, `.../attachments`, `.../logs` | auth | `ticketVisible`: staff read any live ticket | 404 `Couldn't find ticket`, same as missing |
| `POST /api/tickets/{id}/comments`, `.../attachments` | auth | `ticketVisible`, then 409 if trashed, then `canWorkTicket` (junior/mid on a ticket neither theirs nor assigned to them: 403) | 404, same as missing |
| `GET /api/attachments/{id}/file` | auth | `ticketVisible` on the attachment's ticket; `nosniff`; `inline` only for JPEG/PNG/WEBP, else `attachment` and `application/octet-stream` | 404 `Couldn't find attachment`, same as missing |
| `POST /api/tickets/suggest-category` | auth | none | - |
| `PUT /api/tickets/{id}/assign` | junior | `assigned_to IS NULL` (else 403) | 404 |
| `PUT /api/tickets/{id}/unassign` | junior | junior/mid: assignee; senior+: any assigned | 404 |
| `PUT /api/tickets/{id}/suspend`, `/resume`, `/resolve`, `POST .../handover` | junior | assignee (else 403) | 404 |
| `PUT /api/tickets/{id}/force_assign`, `/close` | senior | force-assign: new assignee must be staff (400); close: `Client Approved` (else 409) | 404 |
| `PUT /api/tickets/{id}/client_approve` | auth | creator (else 403) | 404 |
| `DELETE /api/tickets/{id}`, `PUT .../trash`, `PUT .../restore`, `DELETE` and `PUT .../permanent` | auth | `canDeleteTicket`: creator or senior+ (else 403) | 404 |
| `GET /api/settings`, `PUT /api/settings/{key}`, `GET /api/sla`, `PUT /api/sla/{priority}` | senior | none | - |
| `GET /api/analytics/overview` | senior | none | - |
| `GET /api/analytics/technician/{id}` | auth | own ID, or senior+ (else 403 for any other ID); counts, trend, and bottlenecks cover only live tickets assigned to `{id}` | - |
| `GET /api/routing-rules` | junior | none | - |
| `POST /api/routing-rules`, `DELETE /api/routing-rules/{id}` | senior | assignee must be staff | missing rule: 404 |
| `GET`, `POST /api/vip-routing`, `DELETE /api/vip-routing/{id}` | admin | technician must be staff | missing mapping: 404 |
| `GET /api/role-limits` | junior | none | - |
| `PUT /api/role-limits/{role}` | admin | none | - |
| `GET /api/handovers/pending` | auth | `to_user` = caller and Pending | not listed |
| `GET /api/handovers/all` | senior | all Pending | - |
| `POST /api/handovers/{id}/respond` | auth | addressee only; not Pending: 409 | 404 `Handover not found`, same as missing |
| `PUT /api/handovers/{id}/admin_resolve` | senior | Pending (else 409) | missing: 404 |

The ticket list and the ticket read differ on purpose for junior and mid: the list shows only their own, assigned, and unassigned Open tickets, while `GET /api/tickets/{id}` and the thread reads return any live ticket to staff.

## 5. Data model

Source: `sql/schema/001`-`023` (Goose). Selected columns only.

```mermaid
erDiagram
  users ||--o{ tickets : "creates, user_id CASCADE"
  users |o--o{ tickets : "assigned_to SET NULL"
  users |o--o{ tickets : "deleted_by SET NULL"
  users ||--o{ refresh_tokens : "CASCADE"
  users ||--o{ password_reset_tokens : "CASCADE"
  tickets ||--o{ ticket_comments : "CASCADE"
  tickets ||--o{ ticket_attachments : "CASCADE"
  tickets ||--o{ audit_logs : "CASCADE"
  tickets ||--o{ ticket_handovers : "CASCADE"
  users ||--o{ ticket_handovers : "from_user, to_user"
  users ||--o{ routing_rules : "assigned_to CASCADE"
  users ||--o| vip_routings : "client_id UNIQUE"
  users ||--o{ vip_routings : "technician_id"

  users {
    uuid id PK
    varchar email UK
    varchar hashed_password
    varchar role "default client"
    bool requires_password_change
  }
  tickets {
    uuid id PK
    uuid user_id FK
    varchar status "Open, Solved, Client Approved, Closed"
    varchar priority
    varchar category
    varchar subcategory
    timestamptz sla_deadline
    bool is_suspended
    timestamptz suspended_at
    uuid assigned_to FK
    timestamptz deleted_at
    uuid deleted_by FK
  }
  ticket_handovers {
    uuid id PK
    uuid ticket_id FK
    uuid from_user FK
    uuid to_user FK
    varchar status "one Pending per ticket"
    text reason
  }
  refresh_tokens {
    text token_hash PK
    uuid user_id FK
    timestamp expires_at
    timestamp revoked_at
  }
  password_reset_tokens {
    text token_hash PK
    uuid user_id FK
    timestamp expires_at
    timestamp used_at
  }
  routing_rules {
    uuid id PK
    varchar category "unique with subcategory"
    varchar subcategory
    uuid assigned_to FK
  }
  vip_routings {
    uuid id PK
    uuid client_id FK
    uuid technician_id FK
  }
  audit_logs {
    uuid id PK
    uuid ticket_id FK
    uuid user_id FK
    varchar action
  }
```

Standalone tables:

| Table | Key | Contents |
| --- | --- | --- |
| `role_settings` | `role_name` | `max_concurrent_tickets`; seeded junior 3, mid 5, senior 10, admin 999. No `client` row |
| `sla_settings` | `priority_level` | `deadline_hours`; Critical 1, High 4, Medium 24, Low 48 |
| `global_settings` | `key` | `MAX_UPLOAD_SIZE_BYTES`, `business_hours_start`, `business_hours_end`, `business_days`, `business_timezone` |

`tickets.status` and `ticket_handovers.status` are `VARCHAR(50)` without a CHECK constraint. The allowed values live in `cmd/api/ticket_status.go` and as string literals in `sql/queries/*.sql`.

Data access:

- Goose owns the schema (`sql/schema`, `-- +goose Up/Down`). Compose runs it as the `migrate` service, Kubernetes as the `db-migrate` Job.
- sqlc (`sqlc.yaml`, `emit_interface: true`) generates `internal/database` from `sql/queries/*.sql`. Handlers depend on the generated `Querier` interface, not on `*Queries`.
- `go:generate mockgen` in `internal/database/generate.go` produces `MockQuerier` for handler tests.
- `withTx` passes a `Querier` bound to `*sql.Tx` to the callback, so the same query methods run inside or outside a transaction.

## 6. Ticket lifecycle

Status is one column, but the lifecycle also depends on `assigned_to` and `is_suspended`. Every transition is a compare-and-set `UPDATE ... WHERE ... RETURNING *` in `sql/queries/tickets.sql`; zero rows means the precondition failed and the handler returns 403, 404, or 409. All transitions require `deleted_at IS NULL`.

```mermaid
stateDiagram-v2
  state "Open, unassigned" as Unassigned
  state "Open, assigned" as Assigned
  state "Open, suspended" as Suspended
  state "Client Approved" as ClientApproved

  [*] --> Unassigned : CreateTicket
  [*] --> Assigned : CreateTicket with auto-route
  Unassigned --> Assigned : AssignTicket or ForceAssignTicket
  Assigned --> Assigned : ForceAssignTicket or TransferAssignedTicket
  Assigned --> Suspended : SuspendTicket
  Suspended --> Assigned : ResumeTicket
  Suspended --> Assigned : ForceAssignTicket or TransferAssignedTicket
  Assigned --> Unassigned : UnassignTicketOwner or UnassignTicketAdmin
  Suspended --> Unassigned : UnassignTicketOwner or UnassignTicketAdmin
  Assigned --> Solved : ResolveTicket
  Solved --> ClientApproved : ClientApproveTicket
  ClientApproved --> Closed : CloseTicket
```

| Query | `WHERE` guard (besides `id` and `deleted_at IS NULL`) | Effect |
| --- | --- | --- |
| `CreateTicket` | none | `status='Open'`, optional `assigned_to` |
| `AssignTicket` | `assigned_to IS NULL` | sets assignee (claim) |
| `SuspendTicket` | `assigned_to = actor`, not suspended, non-terminal | `is_suspended`, `suspended_at = NOW()` |
| `ResumeTicket` | `assigned_to = actor`, suspended, `suspended_at` unchanged since read | clears suspension, writes new `sla_deadline` |
| `UnassignTicketOwner` | `assigned_to = actor`, non-terminal, `suspended_at` unchanged | clears assignee and suspension, writes `sla_deadline` |
| `UnassignTicketAdmin` | `assigned_to IS NOT NULL`, non-terminal, `suspended_at` unchanged | same, senior+; also restore-unassigned |
| `ForceAssignTicket` | non-terminal, `suspended_at` unchanged | sets assignee, clears suspension, writes `sla_deadline` |
| `TransferAssignedTicket` | `assigned_to = from_user`, non-terminal, `suspended_at` unchanged | handover accept, admin accept, admin reassign |
| `ResolveTicket` | `assigned_to = actor`, non-terminal, not suspended | `status='Solved'` |
| `ClientApproveTicket` | `user_id = actor`, `status='Solved'` | `status='Client Approved'` |
| `CloseTicket` | `status='Client Approved'` | `status='Closed'` (route requires senior) |

"Non-terminal" means `status NOT IN ('Solved','Client Approved','Closed')`, the same set as `isTerminalTicketStatus`. Every assignment write runs under `lockAndCheckUserLimit` in a transaction (claim, force-assign, auto-route create, handover accept/admin accept/reassign, restore). Resume, unassign, force-assign, and handover transfer recompute `sla_deadline` with `deadlineAfterSuspend` from a row read after the lock, and pass that row's `suspended_at` as `expected_suspended_at`, so a concurrent suspend or resume makes the update match no row (409). A handover whose ticket became terminal, or whose target is no longer staff, is cancelled in the same transaction and answered 409; a cap refusal rolls back and leaves it Pending.

Trash is orthogonal to status. `SoftDeleteTicket` sets `deleted_at` and `deleted_by` (`WHERE deleted_at IS NULL`); status, assignee, and SLA fields are untouched. A trashed ticket keeps `assigned_to` but does not count toward the assignee's cap, so restore (`restoreTicketTx`) locks the assignee first: under cap, `RestoreTicket` clears the trash fields; at cap, no longer staff, or deleted, the ticket comes back unassigned through `UnassignTicketAdmin`. `DeleteTicket` (`WHERE deleted_at IS NOT NULL`) hard-deletes (permanent delete from trash, or `purgeExpiredTrash` for tickets trashed more than 30 days ago) and cascades to comments, attachments rows, handovers, and audit logs; attachment blobs are deleted afterwards.

## 7. Key flows

### 7.1 Login and refresh

```mermaid
sequenceDiagram
  participant SPA
  participant API
  participant DB
  SPA->>API: POST /api/login
  API->>DB: GetUserByEmail
  Note over API: bcrypt compare, dummy hash when user is missing
  alt requires_password_change
    API-->>SPA: 403 {"error":"Forbidden"}
    Note over SPA: 403 status alone means password change required
  else valid
    API->>DB: CreateRefreshToken, 60 days
    API-->>SPA: 200 token, refresh_token, user
  end
  SPA->>API: POST /api/refresh, Bearer R1
  API->>DB: BEGIN, ClaimRefreshToken sha256 R1
  alt row claimed
    API->>DB: CreateRefreshToken sha256 R2, COMMIT
    API-->>SPA: 200 token, R2
  else no row, R1 already revoked
    API->>DB: ROLLBACK, RevokeAllRefreshTokensForUser
    API-->>SPA: 401
  else no row, expired or unknown
    API-->>SPA: 401
  else database error
    API->>DB: ROLLBACK
    API-->>SPA: 500, SPA keeps the session
  end
```

Details and rationale: [`design.md`](design.md#refresh-rotation-and-reuse).

### 7.2 Create with category suggestion and auto-routing

The suggestion is a separate endpoint. `handlerTicketsCreate` never calls the ML service.

```mermaid
sequenceDiagram
  participant SPA
  participant API
  participant ML
  participant DB
  SPA->>API: POST /api/tickets/suggest-category, debounced 600 ms
  Note over API: title cut to 255, description to 4000 characters
  API->>ML: POST /api/ml/categorize, 5 s timeout
  alt ML error or non-200
    API-->>SPA: 503, SPA ignores it
  else ok
    API-->>SPA: category, subcategory, confidences
  end
  SPA->>API: POST /api/tickets with the category the user chose
  Note over API: category and subcategory must be in ticketCatalog, else 400
  API->>DB: GetSLAHours, business hours settings
  Note over API: deadline = AddBusinessDuration
  API->>DB: selectAutoAssignee: VIP mapping, then routing rules, unlocked cap pre-check
  alt assignee found
    API->>DB: BEGIN
    API->>DB: GetUserById, LockUserForUpdate, re-check role and cap
    alt at cap or not staff now
      API->>DB: CreateTicket unassigned
    else under cap
      API->>DB: CreateTicket assigned
    end
    API->>DB: COMMIT
  else none
    API->>DB: CreateTicket unassigned, no transaction
  end
  API->>DB: audit TICKET_CREATED, plus AUTO_ROUTED if assigned
  Note over API: notifyAssigned after commit, synchronous, best-effort
  API-->>SPA: 201
```

`selectAutoAssignee` (`ticket_routing.go`) tries the client's VIP technician first. If the technician is missing, not staff, or at cap, it walks `GetAllRoutingRules` (ordered: category+subcategory rules before category-only rules, then by `created_at, id`) and takes the first rule whose category matches and whose subcategory is NULL or equal. Missing, non-staff, and at-cap assignees are skipped. Any other lookup error becomes a 500 through `respondAutoRouteError`.

### 7.3 Claim with the cap transaction

```mermaid
sequenceDiagram
  participant SPA
  participant H as handlerTicketsAssign
  participant DB
  SPA->>H: PUT /api/tickets/ID/assign
  H->>DB: GetTicketById, 404 if missing or invisible, 409 if trashed
  H->>DB: BEGIN via withTx
  H->>DB: LockUserForUpdate actor
  H->>DB: GetRoleLimitByRole, GetActiveTicketsCount
  alt active count at or above cap
    H->>DB: ROLLBACK
    H-->>SPA: 409 limit message
  else under cap
    H->>DB: AssignTicket WHERE assigned_to IS NULL
    alt no row
      H->>DB: ROLLBACK
      H-->>SPA: 403 already assigned
    else row
      H->>DB: COMMIT
      H->>DB: audit TICKET_ASSIGNED
      H-->>SPA: 200
    end
  end
```

Force-assign follows the same pattern with the target user locked and `ForceAssignTicket`. Handover accept uses `forceAssignHandoverTicket`. A cap failure is 409 on every path. Invariant: [`design.md`](design.md#cap--assign-in-one-transaction).

### 7.4 SLA pause and resume

```mermaid
sequenceDiagram
  participant H as handler
  participant DB
  participant S as internal/sla
  H->>DB: SuspendTicket sets is_suspended, suspended_at
  Note over DB: sla_deadline unchanged while paused
  H->>DB: resume: GetTicketById
  H->>DB: GetBusinessHoursSettings
  H->>S: ExtendDeadlineAfterPause old deadline, suspended_at, now
  S-->>H: now plus remaining business time
  H->>DB: ResumeTicket with new sla_deadline WHERE suspended_at = read value
```

The same helper (`deadlineAfterSuspend`) runs on unassign, force-assign, handover transfer, and restore-unassigned, each with the same `suspended_at` compare-and-set. Invariant: [`design.md`](design.md#sla-remaining-business-time).

## 8. Frontend structure

Source: `frontend/src`. React 19, react-router 7, plain CSS (`styles/tokens.css`, `styles/app.css`), no UI kit, no data-fetching library, dark theme only.

```mermaid
flowchart TB
  Main["main.tsx"] --> Router["BrowserRouter"]
  Router --> Auth["auth/AuthProvider: user, ready, client"]
  Auth --> App["App.tsx, routes"]
  App --> Shell["components/AppShell, Dock, RequireRole"]
  App --> Pages["pages/*Page.tsx"]
  Pages --> Comp["components/*"]
  Pages -->|"useAuth().client"| Client["api/client.ts"]
  Auth --> Client
  Auth --> Session["auth/session.ts"]
  Pages --> Domain["pure helpers: tickets, settings, me, analytics, users"]
  Comp --> Domain
  Domain --> RBAC["rbac.ts"]
  Client --> Types["types/api.ts"]
```

| Module | Role |
| --- | --- |
| `api/client.ts` | The only module that calls `fetch`. Adds the Bearer token, parses `{"error"}` into `ApiError`, and on 401 runs one shared refresh (`refreshInFlight`) and retries the request once. A 401 from `/api/refresh` clears the session |
| `auth/session.ts` | Access token in a module variable (memory only); refresh token in `sessionStorage` under `remedylog_refresh`. Reload keeps the session; closing the tab ends it |
| `auth/AuthProvider.tsx` | Creates the client, restores the session on boot with `GET /api/users`, exposes `signIn`, `signOut`, password flows |
| `rbac.ts`, `components/RequireRole.tsx` | Role levels identical to Go; route guard redirects to `/` |
| `tickets/` | Access and action predicates mirroring the SQL guards, catalog (`clipForSuggest` to 4000 chars, 600 ms debounce), formatting, bulk trash loop, queue filters (`queuePollMs` 20 s) |
| `settings/`, `me/`, `analytics/`, `users/` | Pure helpers for the settings pages, account page, analytics charts and ranges, user display |
| `pages/` | One component per route; local `useState`/`useEffect` state |

Bulk trash and bulk restore call the single-ticket endpoints in a loop (`tickets/bulk.ts`); each call succeeds or fails on its own. Tests live in `frontend/tests/*.test.ts`.

## 9. ML service

Source: `service-ml/app/main.py`, `model.py`, `internal/mlclient/client.go`.

| Item | Value |
| --- | --- |
| Endpoint | `POST /api/ml/categorize`; also `GET /api/healthz`, `GET /metrics` |
| Request | `title` 1-255 chars, `description` 1-4000 chars (pydantic); otherwise 422 |
| Response | `category`, `category_confidence` (0-1), optional `subcategory`, `subcategory_confidence`; `None` fields omitted |
| Model | TF-IDF + Multinomial Naive Bayes trained from `app/data/data.csv` into `model.pkl` |
| Thresholds | Category confidence < 0.40 returns `Other`; subcategory confidence < 0.15 omits the subcategory |
| Go client | `http.Client` timeout 5 s, handler context 5 s, no retries; non-200 is an error; forwards `X-Request-ID` and trace context |
| Go error mapping | Any ML error (unreachable, timeout, non-200) returns 503 from `/api/tickets/suggest-category` |
| Isolation | Only the suggest handler calls `MLClient`. Ticket create validates the category against `ticketCatalog` (the same pairs as `frontend/src/tickets/catalog.ts` and the ML labels) and never waits on ML. The SPA swallows suggestion errors |

The Go suggest handler cuts the title to 255 and the description to 4000 characters (rune-safe) before calling ML, matching the pydantic limits, so long input never turns into a 422.

## 10. Observability

| Signal | API | ML |
| --- | --- | --- |
| Logs | `log/slog`. Production: JSON to stderr at Debug level and JSON to `logs/remedylog.json` at Info level via lumberjack (10 MB, 3 backups, 28 days). Other envs: `tint` text to stderr. Sensitive keys and URL passwords are masked. Every line carries `git_sha`, `build_time`, `env`, `hostname`; request lines add request ID, user, status, size, redacted IP | JSON to stderr, Info level |
| Metrics | `/metrics` (unauthenticated, not on the HTTPRoute): `http_requests_total{method,path,status}`, `http_request_duration_seconds{method,path}`, `active_tickets_count`, Go and process collectors | `ml_categorize_requests_total{status}`, `ml_categorize_duration_seconds` |
| Traces | `otelhttp` server spans, OTLP gRPC to `OTEL_EXPORTER_OTLP_ENDPOINT`, service `remedylog-api`, W3C TraceContext + Baggage | FastAPI instrumentation, service `remedylog-ml` |
| Profiling | `/debug/pprof/` and `/debug/pprof/profile`, senior+ | none |
| Dashboards | Grafana (Compose only) provisioned from `grafana/`: request rate, p95 latency, 5xx rate, active tickets, ML rate and p95, goroutines, RSS | same dashboard |

`active_tickets_count` is set from `GetGlobalActiveTicketsCount` at startup and then moved by `Inc`/`Dec` in create, resolve, trash, and restore handlers.

## 11. Decisions and trade-offs

| Decision | Why | Cost or trade-off |
| --- | --- | --- |
| Single `package main` for the API (`cmd/api`) | One binary; handlers share `apiConfig` without exported types; domain rules are isolated as functions (`ticket_status.go`, `ticket_routing.go`, `limits.go`, `tx.go`) | Nothing can import ticket logic from another binary. Revisit when a second binary exists (for example a purge or mail-outbox worker); extract only the ticket domain then |
| sqlc instead of an ORM | SQL is reviewed as SQL; the state machine guards are visible in `tickets.sql`; generated `Querier` is the mock seam | Five list queries repeat the same filter block with different visibility predicates; status literals are repeated across queries |
| State machine as SQL compare-and-set | Each transition is one atomic `UPDATE ... WHERE`, race-free without row locks; handlers check visibility (404) and permission (403) first, so zero rows after that is 409 | Guards are spread over many queries; mock handler tests never execute them, so `guards_integration_test.go` and the `*_pg_test.go` files run them on Postgres |
| Business-hours SLA | Matches helpdesk expectations; pause keeps remaining business time | More code than wall-clock arithmetic (`internal/sla`); settings are read on each deadline computation |
| Cap check and assignment under `SELECT ... FOR UPDATE` in one tx | Concurrent claims for the same technician serialize on the user row, so the cap cannot be exceeded | Lock contention per technician; every assignment path must use `lockAndCheckUserLimit` |
| Fail-closed `withTx` | `withTx` returns `errTxUnavailable` when `runTx` is nil instead of running in autocommit, where `FOR UPDATE` would release immediately | Every test config that reaches `withTx` must set a runner explicitly |
| TF-IDF + Naive Bayes, not an LLM | Small, deterministic, offline, cheap to retrain, testable with a held-out accuracy floor | English only, limited accuracy; weak predictions fall back to `Other` |
| SeaweedFS S3, not MinIO, behind `blob.Store` | `DirStore` for local work, `S3Store` for any S3-compatible endpoint; switching is configuration (`S3_BUCKET`) | Two backends to test; the Kubernetes manifests still mount the local uploads PVC |
| stdlib `http.ServeMux` | Go 1.22+ method and path patterns cover every route; no router dependency | Middleware is composed by hand per route |
| Plain CSS and React, no UI kit or data library, dark only | Small dependency surface; one fetch module; behavior is in pure, tested helpers | Hand-written components and per-page loading state; no cache or request dedup beyond the refresh single-flight |
| Refresh tokens in Postgres, stored as SHA-256 | API pods are stateless; rotation and reuse detection are one `UPDATE` each; revoke-all is a query; a database read leak does not expose usable tokens | A database round trip per refresh. Migration `023` renames the column, so the API image and the migration must ship together; on Kubernetes scale the API to zero, run `db-migrate`, then roll out the new image. Rolling `023` back deletes every refresh token |
| Audit and mail after commit, best-effort | A failed audit insert or SMTP send never rolls back or blocks a ticket change; mail is not sent while holding the user lock | Audit is not guaranteed (logged on failure) and is deleted with the ticket; mail has no retry or outbox |

## 12. Known gaps

These are properties of the current code, not intended behavior.

| Gap | Where | Effect |
| --- | --- | --- |
| `/metrics` has no authentication | `SetupRouter` in `main.go` | Anyone who reaches the API port reads `http_requests_total`, `http_request_duration_seconds`, `active_tickets_count`, and the default Go and process collectors. `/debug/pprof` is senior-only but served by the API itself. Roadmap stage 3e |
| `suspended_at` guard misses a full suspend-and-resume | `ResumeTicket`, `UnassignTicket*`, `ForceAssignTicket`, `TransferAssignedTicket` | A suspend and a resume that both finish between the read and the update leave `suspended_at` NULL again, so the update applies a deadline computed before that pause |
| A pause entirely outside business hours can move the deadline earlier | `ExtendDeadlineAfterPause` in `internal/sla` | With no business time between the pause and the old deadline, the new deadline is the resume time, so wall-clock comparisons show the ticket as breached sooner |
| A missing `role_settings` row for a staff role is reported as a conflict | `handlerTicketsAssign` (403), `handlerTicketsForceAssign` (409) | Both treat the wrapped `sql.ErrNoRows` from `checkUserLimit` as a lost race instead of a 500 |
| Rate limiter keyed by `RemoteAddr` | `middleware_rate_limit.go` (`clientIP`) | Behind a gateway every client shares the proxy's address, so login and refresh share one 12/min bucket per pod; the limiter map is never pruned |
| RWO uploads PVC with 2 backend replicas | `k8s/backend-deployment.yaml`, `backend-uploads-pvc.yaml`, `backend-hpa.yaml` | The volume is mounted even when S3 is configured; on a multi-node cluster the second pod may not schedule or mount it |
| Liveness and readiness both ping the database | `k8s/backend-deployment.yaml`, `handlerReadiness` | A database outage fails liveness and restarts every API pod |
| Trash purge runs in every replica | `go cfg.runTrashPurgeLoop(ctx)` in `main.go`, `trash_purge.go` | Replicas race on the same rows; the loser logs an error. Hourly ticks use `context.Background()` |
| Active-tickets gauge is per pod | `main.go`, `Inc`/`Dec` in ticket and trash handlers | Each pod starts from the database count and then tracks only its own requests; values diverge across replicas |
| SMTP without auth or required TLS | `mailer.go` (`smtp.SendMail(addr, nil, ...)`) | No credentials; TLS only if the server offers STARTTLS; no implicit TLS. The send goroutine is not cancelled when the request context ends |
