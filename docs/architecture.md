# Architecture

This document describes how RemedyLog is built: processes, deployment, code layout, data model, ticket lifecycle, key request flows, and the trade-offs behind them. Three invariants (business-hours SLA, cap+assign under `FOR UPDATE`, refresh-token reuse) are specified in [`design.md`](design.md) and are only referenced here.

Paths are relative to the repository root. Go paths are under `backend-core/` unless stated otherwise.

## 1. Overview

| Component | Tech | Port | Responsibility |
| --- | --- | --- | --- |
| Frontend | React 19, Vite 7, react-router 7, plain CSS; nginx in the image | `8080` in the container (Compose host `8081`), Vite dev `5173` | SPA: queue, ticket page, trash, analytics, settings, account |
| API | Go 1.27, stdlib `net/http`, sqlc, `lib/pq` | `8080` | Auth, RBAC, ticket lifecycle, routing, SLA, workload caps, attachments, mail, metrics |
| ML | Python 3.14, FastAPI, scikit-learn (TF-IDF + Multinomial Naive Bayes) | `8000` | Category/subcategory suggestion only |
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
| `backend` | `8080` | `.env` plus overrides; `SEED_DEMO=1`; `SMTP_HOST=mailpit`; volume `uploads_data` at `/app/uploads` (local attachment store, unused when `S3_BUCKET` is set) |
| `ml` | none | `expose: 8000` only |
| `frontend` | `8081` | Built with `VITE_API_URL=http://localhost:8080`, so the browser calls the API cross-origin |
| `mailpit` | `8025` | SMTP `1025` internal only |
| `jaeger` | `16686`, `4317`, `4318` | All-in-one |
| `prometheus` | `9090` | Scrapes `backend:8080` and `ml:8000` every 15 s |
| `grafana` | `3000` | Provisioned datasource and dashboard from `grafana/` |
| `seaweed` | `8333` | Profile `seaweed`; the overlay `docker-compose.seaweed.yml` sets `S3_*` on the backend |

Host ports bind to `${HOST_BIND_ADDR:-127.0.0.1}`, so by default only the host itself reaches them; `HOST_BIND_ADDR=0.0.0.0` in the root `.env` binds all interfaces. The Postgres password and Grafana `admin` / `admin` are lab defaults that rely on that. A browser on another machine also needs `VITE_API_URL` (frontend build arg) and the backend `PUBLIC_URL` to name a host it can reach. Config bind mounts (`prometheus.yml`, `grafana/`, the SeaweedFS `s3.json`) are read-only. `migrate`, `backend`, `ml`, and `frontend` run as non-root users with `cap_drop: [ALL]` and `no-new-privileges`.

Images built from this repo pin their base images as tag@digest: `golang:1.27.5-alpine3.25` (build) and `alpine:3.25` (runtime) for the API, `python:3.14.11-slim` for ML, `node:26.15.0-alpine3.25` (build) and `nginx:1.30.9-alpine-slim` (runtime) for the frontend. The tags must match `backend-core/go.mod` (`toolchain go1.27.5`), `frontend/.nvmrc`, and `service-ml/.python-version`; `scripts/check-versions` enforces that in CI. Dependabot proposes digest and patch tag updates monthly (Node and Alpine minor too); it ignores the updates that would change a runtime line (Go and Python minor and major, Node major, nginx minor and major). The CI `images` job builds the three images and fails on HIGH or CRITICAL vulnerabilities that have a fixed version (trivy, through `scripts/ci-scan`).

| Image | Build | Runtime layout |
| --- | --- | --- |
| backend | `CGO_ENABLED=0`, `-trimpath`, stripped (`-s -w`), for BuildKit `TARGETOS`/`TARGETARCH` (linux and the builder's own architecture without BuildKit), so arm64 hosts build natively; goose v3.30.2 built with the postgres driver only | `/api`, `goose`, and `sql/schema` root-owned; only `/app/uploads` is writable by uid 1000 |
| ml | Libraries installed in a builder stage; the numpy, scipy, and scikit-learn test suites are deleted | Libraries and `app/` (including the model) root-owned; pip removed from the runtime stage (nothing installs at runtime); runs as uid 1000 |
| frontend | `npm run build` with `VITE_API_URL` | Static files and `nginx.conf` (CSP filled in, `server_tokens off`) root-owned and read-only for nginx; nginx runs as `nginx` (101) on 8080 |

The API and frontend healthchecks use busybox `wget` against `127.0.0.1`; the ML healthcheck uses Python `urllib` against `127.0.0.1` with a 3 s timeout.

### 3.2 Kubernetes

Source: `k8s/base/` (Kustomize base), `k8s/overlays/local/` (kind), `k8s/secrets.example.yaml` (Secret template, applied separately). Namespace `remedylog`. Requires Gateway API (Envoy Gateway) and a CNI that enforces NetworkPolicy. Tested on kind v0.33.0 (Kubernetes v1.37.0, kindnet) with Envoy Gateway v1.10.1.

```mermaid
flowchart TB
  EP["EnvoyProxy remedylog-proxy: externalTrafficPolicy Local"] -.->|"parametersRef of the GatewayClass"| GW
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
  SWS --> SW["Deployment seaweed, Recreate, PVC seaweed-data-pvc"]
  BD -->|"OTLP 4317"| JG["Deployment and Service jaeger"]
  MLD -->|"OTLP 4317"| JG
  MJ["Job db-migrate: wait-for-db, then goose up"] --> DBS
  CJ["CronJob db-backup: 02:00, pg_dump"] --> DBS
  CJ --> BK[("db-backup-pvc, keeps 7 dumps")]
```

File names below are under `k8s/base/` unless a path is given.

| Object | File | Notes |
| --- | --- | --- |
| `Kustomization` | `kustomization.yaml` | Lists every manifest; `images:` sets `newTag` for `przem4l/remedylog-backend`, `-ml`, `-frontend` to `VERSION`. Manifests name the images without a tag; `scripts/check-versions` fails on a drifted `newTag` or a tag written in a manifest |
| Overlay `local` | `k8s/overlays/local/kustomization.yaml` | kind: images `remedylog-{backend,ml,frontend}:local`, `imagePullPolicy: Never` on backend, ml, frontend, and the migrate Job's `goose` container (its `wait-for-db` init container pulls `postgres:15.18`); `CORS_ORIGIN: "http://localhost:8088"`. Its header comment holds the build, apply, and port-forward commands |
| `GatewayClass`, `EnvoyProxy remedylog-proxy`, `Gateway` | `gateway.yaml` | Envoy controller, one HTTP listener on 80. The GatewayClass `parametersRef` points at the EnvoyProxy, which sets `externalTrafficPolicy: Local` on the Envoy Service Envoy Gateway generates, so Envoy sees the client address. On kind the Gateway is `Accepted` but not `Programmed` (no LoadBalancer); access is through `kubectl port-forward` |
| `HTTPRoute` | `httproute.yaml` | `/api` to backend, `/` to frontend. `/metrics` and `/debug/pprof/` fall under `/` and reach nginx, so they are not exposed outside the cluster |
| `ConfigMap remedylog-configmap` | `configmap.yaml` | `ENV=production`, `CORS_ORIGIN` (placeholder, set by the overlay), `ML_URL`, OTLP endpoint, `SEED_DEMO=0`, `TRUSTED_PROXY_CIDRS=10.244.0.0/16`; `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, `SMTP_FROM` commented out (mail off) |
| `Secret remedylog-secrets` | `k8s/secrets.example.yaml` | Not in the Kustomization; copied to the gitignored `k8s/secrets.yaml` and applied before the overlay. `DATABASE_URL`, `JWT_SECRET`, Postgres login, five required `S3_*` keys, optional bootstrap admin, optional `SMTP_USERNAME` and `SMTP_PASSWORD` |
| `backend-deployment` | `backend-deployment.yaml` | RollingUpdate `maxUnavailable: 0`; liveness `GET /api/livez` (no database), readiness `GET /api/healthz` (database ping). No attachment volume: the `S3_*` secret refs are not optional, so a missing key fails the pod at start |
| `db` StatefulSet | `db-statefulset.yaml` | 1 replica, PVC `db-data-db-0`, `fsGroupChangePolicy: OnRootMismatch` (a recursive chown on every start would make PGDATA group-writable, which postgres refuses) |
| `db-migrate` Job | `migrate-job.yaml` | Init container `wait-for-db` (`pg_isready`), then Goose from the backend image. `activeDeadlineSeconds: 600` (fails instead of waiting forever for the database), `ttlSecondsAfterFinished: 600`. The pod template is immutable: delete the Job before applying a new image tag |
| `db-backup` CronJob | `db-backup.yaml` | Plain SQL dump to a `.tmp` file on `db-backup-pvc`, renamed to `remedylog-*.sql` only when `pg_dump` succeeds, then deletes all but the newest 7; a failed run leaves no file. `ttlSecondsAfterFinished: 86400` |
| `seaweed` | `seaweed.yaml` | Deployment (1 replica, strategy `Recreate`: the filer's leveldb store takes a file lock, so a second pod fails at start), Service, PVC, S3 identity ConfigMap. Memory limit 512Mi with `GOMEMLIMIT=400MiB` |
| `jaeger` | `jaeger.yaml` | All-in-one, in-memory store capped at `MEMORY_MAX_TRACES=20000` |

On a fresh apply everything starts at once. Until `db-migrate` has created the schema, a backend pod with `BOOTSTRAP_ADMIN_*` set exits at start (`relation "users" does not exist`) and kubelet restarts it with backoff; without those keys it starts and its API calls fail. It converges once the Job completes (30–68 s on kind). On upgrades the new backend pods roll out while the Job migrates, so a migration must stay compatible with the previous release; `023` is the exception (see §11).

Pod hardening, the same on every workload: `automountServiceAccountToken: false`, seccomp `RuntimeDefault`, `runAsNonRoot`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `readOnlyRootFilesystem: true`. Writable paths:

| Workload | User | Writable | Why |
| --- | --- | --- | --- |
| backend | 1000 | `emptyDir` `/tmp`, 512Mi | Multipart parts over 10 MiB spill there; all such uploads are rejected with 413 |
| ml | 1000 | `emptyDir` `/tmp`, 16Mi | Python `tempfile` |
| frontend | 101 | `emptyDir` `/tmp`, 32Mi | nginx pid file and temp dirs; `error_log /dev/stderr`, so `kubectl logs` shows nginx errors |
| db | 999 | PVC `db-data`; `emptyDir` `/var/run/postgresql`, 1Mi | PGDATA; unix socket and lock file |
| db-migrate | 1000 (`wait-for-db` 999) | none | Goose writes nothing locally |
| db-backup | 999 | PVC `db-backup-pvc` at `/backup` | Dump files |
| seaweed | 1000 | PVC `seaweed-data-pvc` at `/data`; `emptyDir` `/tmp`, 64Mi | Data and filer store; unix sockets between the `weed mini` components |
| jaeger | 10001 | `emptyDir` `/tmp`, 16Mi | The image's declared volume; traces stay in memory |

Backend, ML, and frontend have `preStop: sleep 5 s`: each process stops accepting connections as soon as it gets its stop signal (SIGTERM for the API and uvicorn; SIGQUIT, the nginx image's `STOPSIGNAL`, for nginx, which closes its listeners and finishes open requests), and the sleep keeps it serving until Envoy and kube-proxy have dropped the pod from their endpoints.

NetworkPolicy (`networkpolicy.yaml`):

| Policy | Effect |
| --- | --- |
| `default-deny` | All pods: deny ingress and egress except DNS (53 UDP/TCP) |
| `backend-ingress`, `frontend-ingress` | 8080 only from namespace `envoy-gateway-system` |
| `backend-egress` | To `db:5432`, `ml:8000`, `jaeger:4317/4318`, `seaweed:8333`; a commented SMTP example (`ipBlock`, port 587) |
| `ml-ingress`, `ml-egress` | In from backend on 8000; out to jaeger only |
| `db-ingress` | 5432 from `app: backend`, `app: migrate`, `app: backup` |
| `migrate-egress`, `backup-egress` | To db 5432 only |
| `seaweed-ingress` | 8333 from backend only |
| `jaeger-ingress` | 4317/4318 from backend and ml |

The SMTP egress rule stays commented out until a relay is configured, and nothing in `k8s/` scrapes `/metrics`.

## 4. Backend structure

### 4.1 Go packages

From `go list -f '{{.ImportPath}}: {{.Imports}}' ./...`:

```mermaid
flowchart LR
  main["cmd/api, package main"] --> auth["internal/auth"]
  main --> blob["internal/blob"]
  main --> build["internal/build"]
  main --> db["internal/database, sqlc"]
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
| `internal/database` | sqlc output (`Querier`, `Queries`, models), Testcontainers integration tests |
| `internal/database/dbmock` | `MockQuerier` from mockgen (package `dbmock`); imported only by tests |
| `internal/mlclient` | `MLClient` interface and HTTP client for the ML service; propagates `X-Request-ID` and W3C trace context |
| `internal/mlclient/mlmock` | `MockMLClient` from mockgen (package `mlmock`); imported only by tests |
| `internal/requestid` | Request ID context key and header name |
| `internal/sla` | Business-hours math: `AddBusinessDuration`, `BusinessDurationBetween`, `ExtendDeadlineAfterPause`, `ParseConfig` |

The graph is acyclic. No `internal/*` package imports `cmd/api`; the only internal-to-internal edge in the API binary is `mlclient -> requestid`. The two mock packages import the package they mock (`dbmock -> database`, `mlmock -> mlclient`) and are linked only into test binaries, so `go.uber.org/mock` is not part of the API build.

### 4.2 `cmd/api` by concern

All files are `package main` and share `apiConfig` (`main.go`), which holds `DB database.Querier`, `MLClient`, `sqlDB` (pinger), `runTx`, `lockDB` (`*sql.DB` for the trash purge advisory lock), logger, config strings, `Mailer`, `Blobs`, the auth rate limiter, the trusted proxy networks, and Prometheus collectors.

| Concern | Files | Key symbols |
| --- | --- | --- |
| Startup and routing | `main.go` | `run`, `logLevel`, `newLogHandler`, `maskLogAttr`, `validateJWTSecret`, `validateCORSOrigin`, `validateS3Bucket`, `SetupRouter`, `handlerLiveness`, `handlerReadiness` |
| Advisory locks | `advisory_lock.go` | `tryAdvisoryLock` (session lock, no wait), `advisoryLockedTx` (transaction lock, waits), keys `advisoryLockTrashPurge` (7243001) and `advisoryLockBootstrapAdmin` (7243002) |
| Transactions | `tx.go` | `txRunner`, `sqlTxRunner`, `withTx`, `errTxUnavailable` |
| Middleware | `middleware_auth.go`, `middleware_cors.go`, `middleware_logger.go`, `middleware_metrics.go`, `middleware_rate_limit.go`, `middleware_security_headers.go` | `middlewareAuth`, `middlewareRequireRole`, ticket predicates, `middlewareRequestID`, `middlewareLogger`, `middlewareMetrics`, `routeLabel`, `middlewareAuthRateLimit`, `allowAccount`, `trustedProxies`, `middlewareSecurityHeaders` |
| Auth and users | `handler_auth.go`, `handler_user.go`, `bootstrap.go` | login, refresh, revoke, change/forgot/reset password, `issueTokens`/`issueTokensWith`, `goBackground` (forgot-password work after the response), user CRUD, `bootstrapAdmin` (under `bootstrapTxRunner`) |
| Ticket create and lifecycle | `handler_tickets.go` | create, get, assign, unassign, suspend, resume, force-assign, resolve, client approve, close, suggest category |
| Ticket list | `handler_tickets_list.go` | `handlerTicketsGet`, `parseTicketListQuery` (search, queue filter, sort, facets, paging) |
| Trash | `handler_tickets_trash.go`, `trash_purge.go` | trash, trash list, restore, permanent delete, `hardDeleteTicket`, `runTrashPurgeLoop` (hourly, 30-day retention, only on the replica holding the advisory lock) |
| Ticket domain helpers | `ticket_status.go`, `ticket_routing.go`, `ticket_catalog.go`, `limits.go`, `sla_helpers.go` | status/priority/handover constants, `isTerminalTicketStatus`, `selectAutoAssignee`, the category/subcategory catalog checked on create, `checkUserLimit`, `lockAndCheckUserLimit` (staff role and cap on the locked row), `computeSLADeadline`, `deadlineAfterSuspend` |
| Handovers | `handler_handovers.go` | create, pending, respond, admin resolve (cancel, accept, reassign), `forceAssignHandoverTicket` |
| Thread | `handler_comments.go`, `handler_attachments.go`, `handler_audit_logs.go` | comments, image attachments through `blob.Store`, audit log read |
| Settings | `handler_settings.go`, `handler_sla.go`, `handler_role_limits.go`, `handler_routing.go`, `handler_vip_routing.go` | global and business-hours settings, SLA hours (recomputes deadlines of unassigned active tickets in one tx), role caps, routing rules, VIP mappings |
| Analytics | `handler_analytics.go`, `analytics_range.go` | overview, technician stats, date ranges and buckets |
| Side effects | `audit.go`, `mailer.go` | `audit` (log-and-continue), `smtpConfigFromEnv`, `smtpMailer`, `notifyAssigned`, `notifyComment`, `sendPasswordResetMail` |
| Observability | `metrics.go`, `tracing.go` | `initMetrics(activeTickets)`, `activeTicketsGauge`, `initTracing` |
| Transport helpers | `json.go`, `models.go` | `respondWithError` (`{"error": msg}`), `decodeJSONBody` (1 MiB, unknown fields and trailing data rejected), DTOs and converters |
| Input validation | `validation.go`, `upload_policy.go` | text fields (`textField`, `checkText`), `normalizeEmail`, `lookupEmail`, limits; upload type, extension and file-name policy (`uploadFileName`, `sanitizeUploadFileName`); see §4.6 |
| Demo data | `seed.go` | `seedDemo`, a no-op with a warning when `ENV=production` |

Handler tests use `dbmock.MockQuerier` (and `mlmock.MockMLClient` for the suggest handler) with `passthroughTx` (`tx_test.go`). Tests that prove a transaction boundary use `countingTx` (`handler_tickets_test.go`), which runs `fn` against a separate tx `Querier` and counts the calls. The `*_pg_test.go` files run against Postgres via Testcontainers with `runTx: sqlTxRunner(db)`; `pg_env_test.go` wires the full router with real JWTs, and the lock-race tests hold a user row lock from a second transaction or commit a competing change between a handler's read and its write (`race_handover_trash_pg_test.go`, `sla_recalc_race_pg_test.go`).

Each test package that needs Postgres (`cmd/api`, `internal/database`) starts one container, on the first test that asks for a database (`pg_shared_test.go`); `TestMain` stops it. The migrations run once into a template database. Migration tests that need an older schema get a second template cut at that migration. Every test gets its own database from `CREATE DATABASE … TEMPLATE`, dropped `WITH (FORCE)` when the test ends. Tests therefore see an empty migrated schema and none of each other's rows, sessions, or advisory locks. Tests that never touch Postgres do not need Docker.

`internal/database/guards_integration_test.go` executes the `WHERE` guards of the state-machine queries: `TestConditionalUpdateGuards` takes each conditional ticket `UPDATE` and fails one guard part at a time, checking that no row matches and the stored row is unchanged; `TestHandoverStatusGuards` does the same for the handover status updates. `list_filters_integration_test.go` (`TestTicketListFilters`, `TestTrashListFilters`) runs the queue filters, search, sort orders, and paging against the live and trash list queries.

### 4.3 Startup and request pipeline

`run()` in `main.go`, in order: load `.env` then `../.env` with `loadDotenv` (`dotenv.go`), which skips missing files and never overrides a variable that is already set (process env beats both files, `./.env` beats `../.env`; a file that fails to parse is logged as a warning), read `ENV`, build the logger (`LOG_LEVEL`, §10; an invalid value stops startup), init tracing, require `PORT`, `DB_URL`, `ML_URL`, validate `JWT_SECRET`, `CORS_ORIGIN`, and `S3_BUCKET`, parse `TRUSTED_PROXY_CIDRS` (a value that is not a CIDR stops startup), validate the `SMTP_*` settings with `smtpConfigFromEnv` (an invalid combination stops startup) and build the SMTP mailer if `SMTP_HOST` is set, open and ping Postgres (max 25 open conns), build the blob store, set `runTx: sqlTxRunner(db)` and `lockDB`, run `seedDemo` if `SEED_DEMO` is truthy, run `bootstrapAdmin` in one transaction under `pg_advisory_xact_lock(7243002)`, start the HTTP server and `runTrashPurgeLoop` (`startTrashPurgeLoop`, on a child of the shutdown context), and shut down on SIGINT/SIGTERM with a 5 s deadline. After a clean `server.Shutdown` it waits, within the same deadline, for background jobs started by `goBackground` before the database closes. On both exits (signal, or the server failing) it cancels the purge loop and waits for it within a 5 s deadline (a Warn if it is still running), so the database closes after it. Each purge pass is bounded by `trashPurgePassTimeout` (10 min).

Middleware order, outermost first, from the return of `SetupRouter`:

```text
otelhttp.NewHandler("remedylog-api")
  -> middlewareCors          (answers OPTIONS with 204)
    -> middlewareRequestID   (reuses or generates X-Request-ID, echoes it)
      -> middlewareMetrics   (http_requests_total, http_request_duration_seconds; path is the matched route pattern without the method, e.g. /api/tickets/{id}; 404 and 405 are unmatched; method is GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS, or OTHER)
        -> middlewareLogger  (one line per request: 5xx at Error, 4xx at Debug, others at Info;
                              client_ip resolved through trusted proxies, last IPv4 octet hidden)
          -> middlewareSecurityHeaders (security headers on every /api response)
            -> http.ServeMux (Go 1.22+ method and path patterns)
              -> per route: middlewareAuthRateLimit(class) | middlewareAuth | middlewareRequireRole(min)
```

Server timeouts: read header 10 s, read 30 s, write 30 s, idle 120 s. Handlers use a 5 s context (10 s for SLA updates).

### 4.4 Auth model

| Element | Implementation |
| --- | --- |
| Access token | HS256 JWT, `sub` = user ID, `iss` = `remedylog`, `tv` = the user's `token_version`, 1 h (`issueTokens`). `middlewareAuth` validates it, loads the user row on every request, and answers 401 when `tv` differs from the row. See §4.7 |
| Refresh token | Opaque random string, 60 days; only its SHA-256 hex is stored (`refresh_tokens.token_hash`). `/api/refresh` claims it with a compare-and-set and stores the new one in the same transaction; a revoked token presented again revokes all of the user's refresh tokens and bumps `token_version` (ending their access tokens). Database errors are 500, not 401. See [`design.md`](design.md#refresh-rotation-and-reuse) |
| Rate limit | Per client IP in three classes (credentials, recovery, session) and per typed email for login, change-password and forgot-password, in process memory. See §4.7 |
| Password reset | Token stored as SHA-256; `/forgot-password` always returns the same 200 and never returns the token. For a known email the token write (unused links replaced in one transaction) and the mail run after the response (`goBackground`), so known and unknown emails take the same response path. Reset and first-login change write the password, bump `token_version`, delete the user's unused reset links and refresh tokens, and store the new refresh token in one transaction |
| Roles | `getRoleLevel`: client 10, junior 20, mid 30, senior 40, admin 50; unknown role 0 |
| Route gate | `middlewareRequireRole(min, h)` = `middlewareAuth` plus `level >= getRoleLevel(min)`, else 403 |
| Production guards | `ENV=production`: `JWT_SECRET` at least 32 bytes, `CORS_ORIGIN` set and not `*`, `S3_BUCKET` set (not blank; `validateS3Bucket`), `SEED_DEMO` ignored with a warning |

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

Every route in `SetupRouter`. "Gate" is the route wrapper: `public` (no JWT), `auth` (`middlewareAuth`, any role), or the minimum role of `middlewareRequireRole`. Without a valid JWT every non-public route answers 401; below the minimum role, 403. "Invisible" means `ticketVisible` is false. `TestRBACMatrixPG` (`cmd/api/rbac_matrix_pg_test.go`, rows in `rbac_matrix_rows_test.go`) pins these rules on Postgres, and `TestRBACMatrixCoversEveryRoute` parses `main.go` and fails when a route has no row or lacks its gate rows. JSON bodies are decoded with unknown fields and trailing data rejected (400), so fields such as `user_id`, `role`, `assigned_to`, `status`, or `deleted_at` cannot be set where the handler does not read them.

| Route | Gate | Object-level rule | Invisible or foreign object |
| --- | --- | --- | --- |
| `GET /metrics` | public | none; Compose publishes it on the host, the Kubernetes HTTPRoute does not route it (§4.7) | - |
| `GET /debug/pprof/`, `GET /debug/pprof/profile` | senior | none | - |
| `GET /api/livez`, `GET /api/healthz`, `GET /api/password-policy` | public | none; `livez` answers 200 `OK` without the database, `healthz` pings it (503 when unreachable) | - |
| `POST /api/login`, `/api/refresh`, `/api/revoke` | public, rate-limited (§4.7) | credentials or refresh token in the request | refresh/revoke without a token: 400 |
| `POST /api/users/change-password` | public, rate-limited (§4.7) | email and old password in the body | wrong email or wrong old password: 401, same message for both |
| `POST /api/users/forgot-password` | public, rate-limited (§4.7) | 200 for any non-empty email, known or not; the body never carries the token (it is mailed); empty email or malformed JSON: 400 | unknown email: 200, same as known |
| `POST /api/users/reset-password` | public, rate-limited (§4.7) | the reset token in the body is the only credential; it is consumed once, and any password change deletes the user's other unused links | unknown, expired, already used, or superseded token: 400 `This reset link is invalid or has expired.` |
| `POST /api/users` | admin | role in the body must be valid | - |
| `GET /api/users` | auth | the caller only; JSON has `id`, `created_at`, `updated_at`, `email`, `role` | - |
| `GET /api/users/list` | junior | all users, same fields | - |
| `PUT /api/users/{id}/role` | admin | own ID refused (403), so no route changes the caller's own role | missing user: 404 |
| `POST /api/tickets` | auth | `user_id` is the caller; the assignee comes only from VIP routing or routing rules | - |
| `GET /api/tickets` | auth | client: `user_id` = caller. junior/mid: own, assigned to caller, or unassigned Open. senior+: all. All: not trashed. `user_id=` and `assigned=<id>` filters need senior (else 403); `assigned=none` needs junior (else 400) | not listed |
| `GET /api/trash` | auth | senior+: all trashed; others: trashed tickets they created. Same filter gates as `GET /api/tickets` (`parseTicketListQuery`): `user_id=` and `assigned=<id>` need senior (else 403); `assigned=none` needs junior (else 400) | not listed |
| `GET /api/tickets/{id}`, `.../comments`, `.../attachments`, `.../logs` | auth | `ticketVisible`: staff read any live ticket | 404 `Couldn't find ticket`, same as missing |
| `POST /api/tickets/{id}/comments`, `.../attachments` | auth | `ticketVisible`, then 409 if trashed, then `canWorkTicket` (junior/mid on a ticket neither theirs nor assigned to them: 403), then body validation (§4.6) | 404, same as missing |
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
| `PUT /api/role-limits/{role}` | admin | none | role without a limit row (`client`): 404 |
| `GET /api/handovers/pending` | auth | `to_user` = caller and Pending | not listed |
| `GET /api/handovers/all` | senior | all Pending | - |
| `POST /api/handovers/{id}/respond` | auth | addressee only; not Pending: 409 | 404 `Handover not found`, same as missing |
| `PUT /api/handovers/{id}/admin_resolve` | senior | Pending (else 409) | missing: 404 |

The ticket list and the ticket read differ on purpose for junior and mid: the list shows only their own, assigned, and unassigned Open tickets, while `GET /api/tickets/{id}` and the thread reads return any live ticket to staff.

### 4.6 Input validation

The API validates every input itself; the SPA's form limits are a convenience. Text limits count characters (runes), the same unit as Postgres `VARCHAR(n)`. Postgres rejects a NUL byte in text, so every string that reaches the database is checked for it first and answered with 400, never 500. On ticket and handover endpoints the JSON body is read and validated after the checks of §4.5 (404 visibility, 403 permission, 409 state), so an invisible ticket or a handover addressed to someone else is 404 whatever the body holds (`TestInputValidationPG/body_is_read_after_the_access_checks`). Admin-resolve has no visibility rule (senior+), so there a missing handover is 404 and a settled one 409 before the body is read. Endpoints without a per-row access rule (ticket create, settings, SLA, role limits, users, routing) check their path parameters first (SLA `{priority}`, role-limit `{role}`, a blank setting `{key}`, user `{id}` and the 403 for changing one's own role), then read the body before any database lookup. Tests are in `cmd/api/input_validation_pg_test.go` and `upload_validation_pg_test.go` (real router and Postgres; rejected writes also assert that the row count did not change) and `validation_test.go` (pure helpers).

| Input | Rule | Enforced in | Test |
| --- | --- | --- | --- |
| Every JSON body | At most 1 MiB (413); unknown fields (400); exactly one JSON value, so a second object or trailing bytes are 400 | `decodeJSONBody` | `TestDecodeJSONBodySingleValue`, `TestInputValidationPG/ticket_create/trailing_*` |
| Ticket `title` | Required after trimming; stored trimmed; at most 255 characters; no NUL or other control characters | `ticketTitleField.validate` in `handlerTicketsCreate` | `TestInputValidationPG/ticket_create` |
| Ticket `description` | Required after trimming; at most 10000 characters; no NUL or control characters except tab, LF, CR; stored as sent | `ticketDescriptionField.validate` | `TestInputValidationPG/ticket_create` |
| Ticket `category`, `subcategory`, `priority` | In the catalog (`ticketCatalog`); subcategory trimmed and must belong to the category; priority Low/Medium/High/Critical | `validTicketCategory`, `handlerTicketsCreate` | existing create tests |
| Comment `content` | Required after trimming; at most 5000 characters; multi-line rules as description | `commentField.validate` in `handlerCommentsCreate` | `TestInputValidationPG/comments` |
| Handover `to_user` | Required (400 `to_user is required`); not the caller (400); staff | `handlerHandoversCreate` | `TestInputValidationPG/handover_create` |
| Handover `reason` | Optional; trimmed; blank stored as NULL; at most 1000 characters; multi-line rules | `handoverReasonField.validate` | `TestInputValidationPG/handover_create` |
| Force-assign `assigned_to`, routing rule `assigned_to`, admin reassign `target_user_id` | Required, the nil UUID counts as missing (400) | `handlerTicketsForceAssign`, `handlerRoutingRulesCreate`, `handlerHandoversAdminResolve` | `TestInputValidationPG/required_ids`, `/routing_rules` |
| Routing rule `category`, `subcategory` | Trimmed; same catalog as ticket create; a duplicate category and subcategory is 409 | `handlerRoutingRulesCreate` | `TestInputValidationPG/routing_rules` |
| Handover respond `status`, admin resolve `action` | `Accepted`/`Rejected`; `accept`/`cancel`/`reassign` (else 400) | `handlerHandoversRespond`, `handlerHandoversAdminResolve` | existing handover tests |
| VIP routing `client_id`, `technician_id` | Both required, the nil UUID counts as missing (400); each must exist (404); the technician must be staff (400); a second rule for the same client is 409 | `handlerVIPRoutingCreate` | `TestHandlerVIPRoutingCreate`, `TestAssigneeMustBeStaffWritePG/VIP_routing_create` |
| Category suggestion `title`, `description` | Both required after trimming (400, ML not called); not stored. Sent to the ML service truncated to 255 and 4000 characters, its own limits | `handlerTicketsSuggestCategory` | `TestSuggestCategoryMLInput`, `TestHandlerTicketsSuggestCategory` |
| New user `email` | Trimmed and lowercased; at most 254 bytes; `net/mail` must parse it to exactly the input (no display name, no angle brackets); a dot in the domain; an existing email in any letter case is 409 | `normalizeEmail`, `CreateUser` (`WHERE NOT EXISTS … lower(email)`) | `TestNormalizeEmail`, `TestInputValidationPG/users_create` |
| Login, first-login change, forgot `email` | Trimmed; matched case-insensitively (`GetUserByEmail`). A value no account can have (NUL, control characters, over 254 bytes) skips the query and gets the unknown-email answer: 401 for login and change, the generic 200 for forgot | `lookupEmail` in `loadUserForPasswordCheck` | `TestLookupEmail`, `TestInputValidationPG/auth_email_and_password_input`, `TestLegacyEmailCaseDuplicatesPG` |
| Reset `token` | Required after trimming (400 `Reset token is required`, no lookup); the trimmed token is SHA-256 hashed (`auth.HashOpaqueToken`) and consumed by hash; unknown, expired, or already used is 400 `This reset link is invalid or has expired.` | `handlerResetPassword`, `ConsumePasswordResetToken` | `TestHandlerResetPassword` |
| Passwords (create, first-login change, reset) | The published policy, plus at most 72 bytes (bcrypt's input limit). The byte limit is server-only and not part of `GET /api/password-policy` | `auth.ValidatePassword` | `TestValidatePasswordMaxBytes`, `TestInputValidationPG/*72_bytes` |
| Role (create user, change role, role-limits path) | One of the five roles | `getRoleLevel` | existing tests |
| SLA `{priority}` path, `deadline_hours` | Path: trimmed, then `canonicalSLAPriority` (`Low`/`Medium`/`High`/`Critical` or the same in lower case), else 400 `Invalid priority level`, checked before the body is read. `deadline_hours`: 1 to 8760; a priority without a row is 404 | `handlerUpdateSLA` | `TestHandlerUpdateSLASetting`, `TestInputValidationPG/numeric_ranges` |
| Role limit `limit` | 1 to 1000; a role without a `role_settings` row (`client`) is 404 | `handlerRoleLimitsUpdate` | `TestInputValidationPG/numeric_ranges` |
| Setting value | Key on the allowlist; no NUL or control characters; stored trimmed; at most 255 characters. `MAX_UPLOAD_SIZE_BYTES` is an integer from 1 to 10485760, stored in canonical form; business-hours keys must parse with the other three (`sla.ParseConfig`); `business_timezone` is an IANA name loaded by `sla.LoadTimezone`. Analytics passes the same name to Postgres `AT TIME ZONE`, so before `time.LoadLocation` it refuses names Go accepts but Postgres rejects or may resolve differently: `Local`, `localtime`, and `posixrules` in any letter case (host zones), `posix/` and `right/` prefixes, and non-canonical paths (`path.Clean` changes them, a leading or trailing `/`, any `.` or `\`), for example `Europe//Warsaw`. The name must also be listed in the connected Postgres's `pg_timezone_names` (`TimezoneExists`): the API image (Alpine `tzdata`) loads legacy links such as `US/Eastern`, `Poland`, or `Europe/Kiev`, which the Debian `postgres:15.18` image does not know (`AT TIME ZONE` fails), and `CET`, `EET`, `WET`, and `MET`, which Postgres reads as fixed-offset abbreviations without DST | `validateGlobalSetting`, `sla.LoadTimezone`, `TimezoneExists` | `TestInputValidationPG/settings`, `TestLoadTimezone` |
| Ticket list and trash `q` | Trimmed; at most 200 characters; no NUL, control characters, or invalid UTF-8 (400) | `parseTicketSearch` | `TestInputValidationPG/ticket_list_search` |
| Ticket list `status`, `priority`, `category`, `sort`, `assigned`, `user_id` | Enums or UUIDs (400); `limit` and `offset` fall back to defaults when unparsable and `limit` is capped at 100 | `parseTicketListQuery` | existing list tests |
| Analytics `range` | Presets or calendar days/periods up to 10 years, both counted in calendar dates, so a range the handler accepts in UTC also parses in the business zone, and two days across a DST change stay daily. A day starts at its first local instant: where DST skips midnight (`America/Havana`, `America/Santiago`, `Africa/Cairo`) that is 01:00, the instant Postgres also uses for its buckets. Hourly buckets are the local hours that exist: a skipped hour has no bucket (23 on a spring-forward day), a repeated hour is one bucket (24 on a fall-back day), and a half-hour skip (`Australia/Lord_Howe`) keeps the hour at 02:30. Postgres rows join Go buckets by local wall-clock start, not by instant, because for a repeated local time (fall-back hour, or a midnight repeated in `Atlantic/Azores` or `America/Havana`) Postgres picks the later offset and Go the earlier. Week buckets, if used, start on Monday as `date_trunc('week')` | `parseAnalyticsRange`, `startOfDay`, `bucketsFor`, `fillTrend` | `analytics_range_test.go`, `TestAnalyticsTrendDSTPG`, `TestInputValidationPG/analytics_day_with_a_skipped_midnight` |
| Path IDs | UUID (400) | `parseUUIDParam` | existing tests |

Readers tolerate values stored before this validation: `uploadSizeLimit` and `businessHoursValues` trim the stored value, and `uploadSizeLimit` caps it at 10 MiB. A stored `business_timezone` that `sla.LoadTimezone` refuses (for example `Local` or `Europe//Warsaw`): analytics falls back to `Europe/Warsaw`; business-hours readers (ticket create, SLA update, and every `deadlineAfterSuspend` write on a suspended ticket) fail closed with 500 and log `business_timezone: invalid time zone` until a senior stores a valid zone. A stored name that Go loads but Postgres does not list (for example `US/Eastern`): analytics checks `pg_timezone_names` on every request with a zone other than the default (one extra query) and falls back to `Europe/Warsaw`; SLA business time keeps using the zone, because it is computed in Go and never reaches `AT TIME ZONE` (`TestInputValidationPG/stored_legacy_timezone`). Tests run on the same `postgres:15.18` image as Compose and k8s, so they see the production zone list.

Legacy emails: rows written before emails were stored lowercased may differ only by case. `GetUserByEmail` matches case-insensitively and returns the oldest row (`created_at`, then `id`), so the newer duplicate cannot sign in until an admin renames or removes one of them.

#### Uploads

`POST /api/tickets/{id}/attachments` (`handlerAttachmentsCreate`, `readSingleUpload`, `upload_policy.go`):

| Step | Rule | Status |
| --- | --- | --- |
| Body size | `MAX_UPLOAD_SIZE_BYTES` plus 64 KiB for multipart framing, so a file of exactly the limit is accepted | 413 |
| File size | The part's size above `MAX_UPLOAD_SIZE_BYTES` | 413 |
| File count | Exactly one file part, in the field `attachment`; a second file in any field is refused | 400 |
| Temporary files | `ParseMultipartForm` keeps up to 10 MiB of file data in memory and spills the rest to `os.TempDir` (`multipart-*`). net/http removes those only for the request the server created, and the middlewares hand the handler a copy, so `readSingleUpload` removes the form itself on every refusal and, through the returned `release`, after the handler is done (`TestUploadTempFilesRemovedPG`) | - |
| Type | `http.DetectContentType` on the first 512 bytes must give `image/jpeg`, `image/png` or `image/webp`. The client's file name and `Content-Type` are not trusted, so an executable, SVG or HTML renamed to `.png` is refused | 415 |
| Extension | Lowercased. Kept when it matches the detected type (`.jpg`/`.jpeg`, `.png`, `.webp`); replaced by the detected type's when missing or another image extension (`photo.jpg` with PNG bytes is stored as `photo.png`); any other extension (`.exe`, `.bat`, `.ps1`, `.sh`, `.js`, `.html`, `.svg`, `.php`, …) is refused even when the bytes are a valid image | 415 |
| File name | Last segment after `/` or `\`; invalid UTF-8, control characters (C0, C1, DEL, NUL) and invisible format characters (bidi overrides and isolates such as U+202E, zero-width characters, BOM) removed; leading and trailing spaces and dots trimmed; empty becomes `attachment`; at most 255 characters, cut from the stem so the extension stays | - |
| Per-ticket cap | At most 20 attachments. `createAttachmentCapped` locks the ticket row (`LockTicketForAttachment`, `FOR NO KEY UPDATE`), counts, and inserts in one transaction, so two uploads at 19 cannot both pass (`TestAttachmentCapLockPG` on the SQL, `TestAttachmentCapWiringPG` through the router). The blob is written before the transaction; when the row is not written (409, 404, 500) `deleteOrphanBlob` deletes it on a context detached from the request's cancellation, so a timed-out or disconnected request does not leave an orphan (`TestUploadValidationPG/per-ticket_cap`, `/concurrent_uploads_at_the_cap`, `TestHandlerAttachmentsCreateCleanupOutlivesRequest`) | 409 `Attachment limit reached` |
| Storage | The blob key is a new UUID plus the detected type's extension; the client's name is only the display name | - |
| Serving | `nosniff`; `inline` only for JPEG/PNG/WEBP; the name in `Content-Disposition` is encoded by `mime.FormatMediaType` (§4.5) | - |

Decisions: attachments are images only in 1.0 (no PDF or text); the cap is 20 per ticket; `MAX_UPLOAD_SIZE_BYTES` cannot exceed 10 MiB; new emails are stored lowercased and every email lookup is case-insensitive.

### 4.7 Authentication and sessions

**Rate limits** (`middleware_rate_limit.go`). Token buckets in process memory (`authRateLimiter`), one set per API process. The per-IP check is middleware in front of the handler; the per-account check runs in the handler after the body is decoded and before the user lookup, so a known and an unknown email get the same 429 `{"error":"Too many requests"}` at the same count. Values that no account can have (`lookupEmail` false) are limited per IP only.

| Class | Routes | Key | Burst, then |
| --- | --- | --- | --- |
| `credentials-ip` | `POST /api/login`, `POST /api/users/change-password` | client IP | 5, then 1 per 5 s |
| `credentials-account` | same two, shared bucket | SHA-256 (first 16 bytes) of the typed email, trimmed and lowercased | 5, then 1 per minute |
| `recovery-ip` | `POST /api/users/forgot-password`, `POST /api/users/reset-password` | client IP | 5, then 1 per 12 s |
| `recovery-account` | `POST /api/users/forgot-password` | as `credentials-account` | 3, then 1 per 15 min; over it the response is the same 200 and no token is written and no mail sent |
| `session-ip` | `POST /api/refresh`, `POST /api/revoke` | client IP | 30, then 1 per second |

IPv6 clients are keyed by their `/64`. Each class has its own map, least-recently-used list, and lock, so a flood of one class cannot evict, reset, or slow down another. A bucket unused for its full refill time (burst times interval) is the same as a new one and is dropped from the tail of the list when its class is next used. A class holds at most `limiterMaxKeysPerClass` (20,000) buckets, about 6 MB; at the cap the least recently used bucket is evicted rather than refusing everyone. When idle eviction leaves a quarter of the peak or less, the map is rebuilt so its memory is returned. The clock is injected, so tests do not sleep.

**Client IP and trusted proxies.** `TRUSTED_PROXY_CIDRS` is a comma-separated list of CIDRs (default empty; a bad value stops startup). When the TCP peer is not in it, the peer is the client and `X-Forwarded-For` is ignored. When the peer is trusted, `X-Forwarded-For` (all header lines, comma separated) is read from the right: trusted entries are skipped, the first untrusted entry is the client. Entries left of it come from the client and are never used; an entry that is not an IP, or a header with only trusted entries, falls back to the peer. The request log's `client_ip` uses the same resolution. Kubernetes sets `10.244.0.0/16` (kind pod network, where the Envoy Gateway pods run; `backend-ingress` admits only that namespace). Compose sets it empty because the API port is published directly.

**JWT validation** (`internal/auth/jwt.go`). `ValidateJWT` accepts only HS256 (`none`, HS384, and HS512 with the same secret are refused), requires `exp` and checks it, requires `iss` = `remedylog`, and requires `sub` to be a UUID.

**Revocation.** `users.token_version` (migration `024`) is copied into each access token as `tv`; a token without `tv` (signed before `024`) counts as 0. `UpdateUserPassword` increments it, so a password reset or first-login change ends every access token issued before it at once, in the same transaction that deletes the user's refresh tokens and signs the new session with the new version. The old refresh tokens are deleted, not revoked, so a device still holding one gets a plain 401 instead of triggering reuse detection against the new session. Refresh reuse (an already revoked token presented again) revokes every refresh token and bumps `token_version` in one transaction (`BumpUserTokenVersion`), so it also ends every access token of the user; if either write fails the answer is 500. Refresh, reuse handling, login, the password change, and the forgot-password token write all lock the user row first (users before `password_reset_tokens` and `refresh_tokens`), so a refresh that races a password change either ends before it and has its new refresh token deleted, or starts after it and finds no token (401, not reuse). Login checks the password with bcrypt on an unlocked read, then creates the session under the user lock only if the hash and `token_version` are unchanged; otherwise it is 401 like a wrong password, so a reset or reuse revocation that commits during bcrypt is not undone by a session made with the old credentials. The first-login change checks the hash the same way. A password change also deletes the user's unused reset links. `middlewareAuth` answers 401 only when the user row is missing; any other database error in that lookup is 500, so the SPA keeps its session. The role is read from the database on every request, so a role change needs no revocation: a demoted user's existing token loses the old role immediately. There is no user deactivation or deletion feature.

**Logout.** `POST /api/revoke` revokes the presented refresh token only. The access token is not revoked; the SPA drops it from memory, and a copy of it stays valid until `exp` (at most 1 h). A logged-out refresh token presented again is revoked, so it counts as reuse and ends every session of the user.

**Where the SPA keeps tokens.** The access token lives in a module variable (memory). The refresh token is in `sessionStorage`, so a reload keeps the session and closing the tab ends it. Script running in the SPA origin (XSS) could read it; the CSP below is the mitigation. An `httpOnly` cookie would hide it from script but needs cookie-based CSRF protection and a same-site API in every deployment, while Compose runs the SPA and API on different origins (`:8081`, `:8080`); it is deferred.

**Headers.** `middlewareSecurityHeaders` sets on every `/api` response: `X-Content-Type-Options: nosniff`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`. The attachment download keeps its own `Content-Type` and `Content-Disposition`; the SPA fetches it with `fetch()` and shows a `blob:` URL. nginx (`frontend/nginx.conf`) sets on every SPA response:

| Header | Value |
| --- | --- |
| `Content-Security-Policy` | `default-src 'self'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src 'self' blob: data:; connect-src 'self' <API origin>; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'` |
| `X-Frame-Options` | `DENY` |
| `X-Content-Type-Options` | `nosniff` |
| `Referrer-Policy` | `no-referrer` (the reset page carries `?token=` and loads Google Fonts) |

`<API origin>` is filled at image build from `VITE_API_URL` (Compose: `http://localhost:8080`; Kubernetes: empty, same origin). The build fails if the value is not a plain `http(s)` origin. The built `index.html` has no inline script or style. The reset page reads `?token=` once and replaces the URL without it.

**Exposed surface.**

| Surface | Compose | Kubernetes |
| --- | --- | --- |
| API `/api/*` | host port `8080` | HTTPRoute `/api` |
| `/metrics` (no auth), `/debug/pprof` (senior+) | host port `8080` | not routed (`/` goes to nginx); backend ingress only from `envoy-gateway-system` |
| ML `:8000` | compose network only | NetworkPolicy: backend only |
| Jaeger | host ports `16686`, `4317`, `4318` | NetworkPolicy: OTLP from backend and ML only |
| Postgres, Prometheus, Grafana, Mailpit UI | host ports `5433`, `9090`, `3000`, `8025` | Postgres in-cluster only; the rest are not deployed |

Compose publishes everything on the host for the local lab; it is not a deployment target.

## 5. Data model

Source: `sql/schema/001`-`024` (Goose). Selected columns only.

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
    int token_version "bumped by a password change and by refresh-token reuse"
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
- `go:generate mockgen` in `internal/database/generate.go` produces `dbmock.MockQuerier` (`internal/database/dbmock`) for handler tests.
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
| `ResumeTicket` | `assigned_to = actor`, suspended, `suspended_at` and `sla_deadline` unchanged since read | clears suspension, writes new `sla_deadline` |
| `UnassignTicketOwner` | `assigned_to = actor`, non-terminal, `suspended_at` and `sla_deadline` unchanged | clears assignee and suspension, writes `sla_deadline` |
| `UnassignTicketAdmin` | `assigned_to IS NOT NULL`, non-terminal, `suspended_at` and `sla_deadline` unchanged | same, senior+; also restore-unassigned |
| `ForceAssignTicket` | non-terminal, `suspended_at` and `sla_deadline` unchanged | sets assignee, clears suspension, writes `sla_deadline` |
| `TransferAssignedTicket` | `assigned_to = from_user`, non-terminal, `suspended_at` and `sla_deadline` unchanged | handover accept, admin accept, admin reassign |
| `ResolveTicket` | `assigned_to = actor`, non-terminal, not suspended | `status='Solved'` |
| `ClientApproveTicket` | `user_id = actor`, `status='Solved'` | `status='Client Approved'` |
| `CloseTicket` | `status='Client Approved'` | `status='Closed'` (route requires senior) |
| `UpdateTicketSLADeadline` | `assigned_to IS NULL`, non-terminal (the filter of `ListUnassignedActiveTicketsByPriority`) | writes `sla_deadline` after an SLA policy change (`PUT /api/sla/{priority}`) |

"Non-terminal" means `status NOT IN ('Solved','Client Approved','Closed')`, the same set as `isTerminalTicketStatus` (and `isTerminalStatus` in `frontend/src/tickets/catalog.ts`). Every assignment write runs under `lockAndCheckUserLimit` in a transaction (claim, force-assign, auto-route create, handover accept/admin accept/reassign, restore). Resume, unassign, force-assign, and handover transfer recompute `sla_deadline` with `deadlineAfterSuspend` from a row read after the lock, and pass that row's `suspended_at` and `sla_deadline` as `expected_suspended_at` and `expected_sla_deadline`, so a concurrent suspend, resume, or deadline rewrite makes the update match no row (409). An SLA policy change (`handlerUpdateSLA`, `recalculateUnassignedTicketSLAs`) lists the unassigned active tickets of the priority and then updates each one. A ticket claimed or resolved between the list and its update no longer matches `UpdateTicketSLADeadline` and keeps its deadline (`TestSLAPolicyChangeSkipsTicketsChangedAfterListPG`). A ticket hard-deleted during a handover transfer is answered 409 (`errHandoverAssignmentChanged`). A handover whose ticket became terminal, or whose target is no longer staff, is cancelled in the same transaction and answered 409; a cap refusal rolls back and leaves it Pending.

Trash is orthogonal to status. `SoftDeleteTicket` sets `deleted_at` and `deleted_by` (`WHERE deleted_at IS NULL`); status, assignee, and SLA fields are untouched. A trashed ticket keeps `assigned_to` but does not count toward the assignee's cap, so restore (`restoreTicketTx`) locks the assignee first: under cap, `RestoreTicket` clears the trash fields; at cap, no longer staff, or deleted, the ticket comes back unassigned through `UnassignTicketAdmin`. `DeleteTicket` (`WHERE deleted_at IS NOT NULL`) hard-deletes (permanent delete from trash, or `purgeExpiredTrash` for tickets trashed more than 30 days ago) and cascades to comments, attachments rows, handovers, and audit logs; attachment blobs are deleted afterwards.

## 7. Key flows

### 7.1 Login and refresh

```mermaid
sequenceDiagram
  participant SPA
  participant API
  participant DB
  SPA->>API: POST /api/login
  Note over API: per-IP bucket (middleware), then per-email bucket, 429 when empty
  API->>DB: GetUserByEmail
  Note over API: bcrypt compare, dummy hash when user is missing
  API->>DB: BEGIN, LockUserForUpdate
  alt hash or token_version changed since the read
    API->>DB: ROLLBACK
    API-->>SPA: 401 {"error":"Incorrect email or password"}
  else requires_password_change
    API->>DB: ROLLBACK
    API-->>SPA: 403 {"error":"Forbidden"}
    Note over SPA: 403 status alone means password change required
  else valid
    API->>DB: CreateRefreshToken, 60 days, COMMIT
    API-->>SPA: 200 token (tv = token_version), refresh_token, user
  end
  SPA->>API: GET /api/..., Bearer access token
  API->>DB: GetUserById
  Note over API: 401 when the user is missing or tv differs from users.token_version, other DB errors 500
  SPA->>API: POST /api/refresh, Bearer R1
  API->>DB: BEGIN, GetRefreshToken sha256 R1, LockUserForUpdate
  API->>DB: ClaimRefreshToken sha256 R1
  alt row claimed
    API->>DB: CreateRefreshToken sha256 R2, COMMIT
    API-->>SPA: 200 token (current tv), R2
  else no row, R1 already revoked
    API->>DB: ROLLBACK
    API->>DB: BEGIN, GetRefreshToken, LockUserForUpdate, GetRefreshToken
    API->>DB: RevokeAllRefreshTokensForUser, BumpUserTokenVersion, COMMIT
    API-->>SPA: 401 (every access and refresh token of the user ended)
  else unknown R1 (no row at the first read)
    API->>DB: ROLLBACK
    API-->>SPA: 401, no second transaction
  else no row, expired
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

Force-assign follows the same pattern with the target user locked and `ForceAssignTicket`. Handover accept uses `forceAssignHandoverTicket`. A cap failure is 409 on claim, force-assign, and handover; auto-route create falls through to the next candidate or creates the ticket unassigned (§7.2), and restore brings the ticket back unassigned (§6). Invariant: [`design.md`](design.md#cap--assign-in-one-transaction).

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
  S-->>H: max(old deadline, now plus remaining business time)
  H->>DB: ResumeTicket with new sla_deadline WHERE suspended_at and sla_deadline = read values
```

The same helper (`deadlineAfterSuspend`) runs on unassign, force-assign, handover transfer, and restore-unassigned, each with the same compare-and-set on `suspended_at` and `sla_deadline`. Invariant: [`design.md`](design.md#sla-remaining-business-time).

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
| `api/client.ts` | The only module that calls `fetch`. Adds the Bearer token, parses `{"error"}` into `ApiError`, and on 401 runs one shared refresh (`refreshInFlight`) and retries the request once. A 401 from `/api/refresh` clears the session and notifies the `onSessionEnded` listeners |
| `auth/session.ts` | Access token in a module variable (memory only); refresh token in `sessionStorage` under `remedylog_refresh`. Reload keeps the session; closing the tab ends it |
| `auth/AuthProvider.tsx` | Creates the client, restores the session on boot with `GET /api/users`, exposes `signIn`, `signOut`, password flows. Subscribes to `onSessionEnded` and sets the user to `null` when a refresh is refused mid-session, so `AppShell` redirects to `/login` |
| `rbac.ts`, `components/RequireRole.tsx` | Role levels identical to Go; route guard redirects to `/` |
| `tickets/` | Access and action predicates mirroring the SQL guards; catalog (`clipForSuggest` to 4000 chars, 600 ms debounce; `loadCategorySuggestion` turns any ML failure into no suggestion, `categoryFromSuggestion` fills the form only until the user picks a category, `subcategoryForCreate` sends `null` for a category without subcategories); formatting; the bulk trash loop and the list state after it (`trashableTicketIds`, `settleQueueBulkTrash`, `settleTrashBulk`); queue filters (`queuePollMs` 20 s) |
| `settings/`, `me/`, `analytics/`, `users/` | Pure helpers for the settings pages, account page, analytics charts and ranges, user display |
| `text.ts`, `tickets/attachments.ts`, `settings/hours.ts` | Form limits that mirror §4.6: title 255, description 10000, comment 5000 and handover reason 1000 characters counted in code points (not UTF-16 units) on the trimmed value the SPA sends; the attachment extension rule of `upload_policy.go`; `MAX_UPLOAD_SIZE_BYTES` 1 to 10485760. The API stays the guard |
| `tickets/sections.ts`, `components/TicketMetricChips.tsx` | The ticket page loads comments, attachments and audit in parallel after the ticket itself (each section keeps its own error); only the SLA chips re-render every second. `ticketLoadFailure`: a 403 or 404 on the ticket sends the viewer back to the queue with the API message, other errors stay on the page |
| `a11y.ts`, `components/focus.ts` | `aria-invalid`/`aria-describedby` wiring for field errors and focus moves after a panel opens or closes. Error paragraphs use `role="alert"`, flashes and loading/empty text `role="status"` |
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
| Logs | `log/slog`. Production: one JSON stream to stdout at Info level, no log file. Other envs: `tint` text to stderr at Debug level. `LOG_LEVEL` (`debug`, `info`, `warn`, `error`, case-insensitive) overrides the level; any other value stops startup. Sensitive keys and URL passwords are masked. Every line carries `git_sha`, `build_time`, `env`, `hostname`; request lines add request ID, user, status, size, redacted IP | JSON to stderr, Info level |
| Metrics | `/metrics` (unauthenticated, not on the HTTPRoute): `http_requests_total{method,path,status}`, `http_request_duration_seconds{method,path}` (`path` is the route pattern or `unmatched`; `method` is a standard method or `OTHER`), `active_tickets_count`, Go and process collectors | `ml_categorize_requests_total{status}`, `ml_categorize_duration_seconds` |
| Traces | `otelhttp` server spans, OTLP gRPC to `OTEL_EXPORTER_OTLP_ENDPOINT`, service `remedylog-api`, W3C TraceContext + Baggage | FastAPI instrumentation, service `remedylog-ml`, OTLP gRPC to `OTEL_EXPORTER_OTLP_ENDPOINT` through the provider from `build_tracer_provider()`. `OTEL_SDK_DISABLED=true` installs no provider and exports nothing; `tests/conftest.py` sets it, Compose and Kubernetes leave it unset |
| Profiling | `/debug/pprof/` and `/debug/pprof/profile`, senior+ | none |
| Dashboards | Grafana (Compose only) provisioned from `grafana/`: request rate, p95 latency, 5xx rate, active tickets, ML rate and p95, goroutines, RSS | same dashboard |

`active_tickets_count` is read from the database (`GetGlobalActiveTicketsCount`) when Prometheus scrapes, cached for 15 s counted from the end of the query, with a 2 s query timeout; concurrent scrapes wait for one query. On a failed read the last value is kept and a Warn is logged. Every pod reports the same global value, so the Grafana panel uses `max(active_tickets_count)`.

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
| SeaweedFS S3, not MinIO, behind `blob.Store` | `DirStore` for local work, `S3Store` for any S3-compatible endpoint; switching is configuration (`S3_BUCKET`), and `ENV=production` refuses to start without it | Two backends to test; Compose and Kubernetes use different ones by default |
| Kustomize base plus overlays for Kubernetes | Plain YAML in `k8s/base`; one image tag in the base `images:` that `scripts/check-versions` holds equal to `VERSION`; per-cluster values (image names, pull policy, `CORS_ORIGIN`) live in an overlay instead of edits to the base | The Secret stays outside Kustomize and is applied separately first; the repo ships only the kind overlay, so a real cluster needs its own |
| S3 required on the cluster, no uploads PVC | API pods hold no state, so 2-3 replicas, the HPA, and rolling updates work on any node; the API root filesystem can be read-only | A missing `S3_*` key stops the pod at start; SeaweedFS is one pod on an RWO claim with `Recreate`, so attachments are unavailable while it restarts; its data is not in the SQL backup |
| Migrations as a Job in the same overlay, not an initContainer per replica | One `kubectl apply -k`; Goose runs once per apply instead of on every backend start; `wait-for-db` keeps the Job's `backoffLimit` for real failures | On a fresh apply the backend restarts with backoff until the Job finishes (30–68 s on kind). The Job template is immutable, so an upgrade deletes the Job first; new backend pods roll out while it migrates, so each migration must work with the previous release |
| `replicas: 2` kept on the backend and ML Deployments next to their HPAs | A fresh apply, and the restore runbooks that scale the API to 0, get the Deployment back to 2 pods from the manifest alone, also on a cluster without metrics-server where the HPA does not act | `kubectl apply -k` resets a Deployment the HPA has scaled out (backend up to 3, ML up to 4) back to 2 until the HPA scales it up again, so an upgrade under load briefly runs with fewer pods |
| `externalTrafficPolicy: Local` on the Envoy Service (EnvoyProxy `remedylog-proxy`) | No SNAT hop, so Envoy sees the client address and the per-IP rate limits and `client_ip` logs work without PROXY protocol | A node without an Envoy pod drops LoadBalancer and NodePort traffic; cloud load balancers skip such nodes through the health-check node port, anything else must target nodes that run Envoy |
| stdlib `http.ServeMux` | Go 1.22+ method and path patterns cover every route; no router dependency | Middleware is composed by hand per route |
| Plain CSS and React, no UI kit or data library, dark only | Small dependency surface; one fetch module; behavior is in pure, tested helpers | Hand-written components and per-page loading state; no cache or request dedup beyond the refresh single-flight |
| Refresh tokens in Postgres, stored as SHA-256 | API pods are stateless; rotation and reuse detection are one `UPDATE` each; revoke-all is a query; a database read leak does not expose usable tokens | A database round trip per refresh. Migration `023` renames the column, so the API image and the migration must ship together; on Kubernetes scale the API to zero, run `db-migrate`, then roll out the new image. Rolling `023` back deletes every refresh token |
| Access-token revocation by `users.token_version` | One integer per user, read in the user lookup `middlewareAuth` already does; a password change or refresh reuse ends all access tokens at once. No denylist table, no extra query | Per-user only: there is no way to end one access token. Logout ends the refresh token and leaves the access token valid until `exp` (at most 1 h); the SPA forgets it |
| Refresh token in `sessionStorage`, access token in memory | Works when the SPA and API are on different origins (Compose) without cookies or CSRF tokens; a reload keeps the session, closing the tab ends it | An XSS could read the refresh token; the SPA CSP (no inline script, `connect-src` limited to the API) is the mitigation. An `httpOnly` cookie is deferred until every deployment is same-site |
| Auth rate limits in process memory, per IP and per account | No shared store; per-class buckets keep refresh traffic from using up the login budget; the per-account bucket caps guesses against one email from many IPs | Limits are per pod (with N replicas a client gets N times the budget) and reset on restart. Anyone can keep a known email at 429 on login by sending wrong passwords (account lockout as denial of service); a valid session is not affected. Memory is capped per class (20,000 buckets, least recently used evicted), so a flood of new keys (many IPv6 /64s or emails) can push out a limited bucket and give that client a fresh burst; the per-IP and per-account classes still limit it independently |
| Login issues the session under the user row lock | A password reset or refresh-reuse revocation that commits during bcrypt cannot be undone by a login with the old credentials; same lock order as refresh and password change | One short transaction per successful login; a login that races a reset or reuse is 401 and the user retries |
| Base images pinned as tag@digest; one version file per runtime | A rebuild gets the same bases; `go.mod`, `.nvmrc`, and `.python-version` drive CI setup, and `scripts/check-versions` fails when a Dockerfile tag or a staticcheck, gosec, sqlc, or mockgen pin drifts | Security fixes in a base image arrive only through the monthly Dependabot PRs or a manual bump; the trivy scan in CI fails once a fix exists, so a pinned image with a fixable HIGH or CRITICAL vulnerability blocks the pipeline until it is bumped; a Go, Node, or Python bump touches the Dockerfile and the version file in one PR |
| Compose ports on loopback by default | The lab credentials (Postgres `password`, Grafana `admin` / `admin`, open `/metrics`) are not reachable from the network unless `HOST_BIND_ADDR` is changed | Using the stack from another machine needs `HOST_BIND_ADDR=0.0.0.0` plus a reachable host in `VITE_API_URL` and `PUBLIC_URL` |
| Audit and mail after commit, best-effort | A failed audit insert or SMTP send never rolls back or blocks a ticket change; mail is not sent while holding the user lock | Audit is not guaranteed (logged on failure) and is deleted with the ticket; mail has no retry or outbox |

## 12. Known gaps

These are properties of the current code, not intended behavior.

| Gap | Where | Effect |
| --- | --- | --- |
| `/metrics` has no authentication | `SetupRouter` in `main.go` | Anyone who reaches the API port reads `http_requests_total`, `http_request_duration_seconds`, `active_tickets_count`, and the default Go and process collectors. Compose publishes the port on host loopback (all interfaces with `HOST_BIND_ADDR=0.0.0.0`); the Kubernetes HTTPRoute does not route `/metrics`. `/debug/pprof` is senior-only but served by the API itself |
| Parallel refreshes of one token end the session | `handlerRefresh`, `respondUnclaimableRefresh`; `frontend/src/api/client.ts` (`refreshInFlight`) | There is no grace window: when one refresh token is presented twice at once, the requests serialize on the user row lock, one rotates it (200) and each other one finds it revoked and is handled as reuse (401), which also ends the session the winner just received. The SPA single-flights refresh within one tab (one `createApiClient` per `AuthProvider`), but a duplicated browser tab copies `sessionStorage`, so two tabs hold the same refresh token; the first refresh in one of them signs both out once the other refreshes. Pinned by `TestInvariantConcurrentRefreshSameTokenPG` |
| Rate limits are per process | `authRateLimiter` in `middleware_rate_limit.go` | Each API pod has its own buckets, so with 2-3 replicas the effective limit is 2-3 times the configured one, and a restart empties them. A flood of more than 20,000 new keys in one class within its refill time evicts the least recently used buckets of that class, including limited ones. `TRUSTED_PROXY_CIDRS` must match the Envoy pod network; if it is empty behind a proxy, all clients share the proxy's buckets |
| The whole pod CIDR is a trusted proxy | `TRUSTED_PROXY_CIDRS` in `k8s/base/configmap.yaml`, `trustedProxies.clientAddr` | `10.244.0.0/16` covers every pod, not only Envoy. A client inside the cluster that goes through Envoy (and, on kind, a `kubectl port-forward` session) is skipped as a proxy, so the `X-Forwarded-For` entry it writes itself becomes its client IP: it can pick its rate-limit bucket and its `client_ip` in logs. Clients outside the cluster are not affected |
| Gateway not `Programmed` on kind | `k8s/base/gateway.yaml`, kind | kind has no LoadBalancer, so the Gateway gets no address; it is `Accepted`, and the only way in is `kubectl port-forward` to the Envoy Service. The external path (LoadBalancer, `externalTrafficPolicy: Local`) is not exercised there |
| Backend `/tmp` is used only by uploads that end rejected | `readSingleUpload`, `k8s/base/backend-deployment.yaml` (`emptyDir` 512Mi) | Only a multipart part over 10 MiB spills to disk, and every such upload is 413. A slow client holds each spill for up to the 30 s read timeout, so many parallel oversized uploads can still fill the `sizeLimit` and get the pod evicted |
| Startup errors are plain text | `main` in `main.go` | A configuration error that stops the API is printed as one plain line on stderr, not through the JSON logger, so a log pipeline that parses `ENV=production` JSON does not parse it; `kubectl logs` shows it |
| Attachments are not in the SQL backup | `k8s/base/seaweed.yaml` (`seaweed-data-pvc`), `k8s/base/db-backup.yaml` | `db-backup` and the restore in [`kubernetes.md`](kubernetes.md#postgres-backup) cover Postgres only. Losing `seaweed-data-pvc` loses every attachment while the rows that point at them remain |
| Case-insensitive email uniqueness has no index | `CreateUser` (`WHERE NOT EXISTS … lower(email)`), `users.email` `UNIQUE` | New emails are stored lowercased, so two concurrent creates of the same address still hit the unique constraint. Rows created before normalization may differ only by case; `GetUserByEmail` then returns the oldest, and the other account cannot log in |
| SMTP without `SMTP_TLS` falls back to plain text | `mailer.go` (`smtpTLSOpportunistic`) | With `SMTP_TLS` empty (the Mailpit default) the mailer upgrades only when the server offers STARTTLS, so an attacker on the path who strips the offer reads the message, reset links included. Credentials are still not sent: AUTH PLAIN refuses a remote host without TLS and the send fails. Set `SMTP_TLS=starttls` or `tls` for a real relay |

## 13. Claims and the tests that hold them

Behavioural claims from `README.md`, [`usage.md`](usage.md), [`design.md`](design.md), and the project's working rules, each with the code that implements it and the tests that fail if it stops being true. Go tests are in `backend-core/cmd/api` unless a package is named; `*PG` tests run the real router (or SQL) on Postgres. Python tests are in `service-ml/tests`, frontend tests in `frontend/tests`. Tests named `TestClaims*`, `test_claims_*.py`, and `claims-*.test.ts` were written for this audit. Tests named `TestInvariant*`, `TestProperty*`, and the SLA compare-and-set tests were written for the three design invariants.

Status: **tested** (an existing test holds it); **added** (a claims test now holds it); **corrected** (the claim was false or overstated; the wording here and in the README or `usage.md` now matches the code, and the test pins the actual behaviour); **added (invariant)** (one of the three design invariants; concurrency or property tests were added and what they found was fixed); **limitation** (not covered by CI; stated in the README).

### Auth and sessions

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| Forgot password answers the same 200 for every email; the JSON never has `reset_token` | `handlerForgotPassword` | `TestHandlerForgotPassword`, `TestForgotPasswordResponsePath`, `TestResetTokenLifecyclePG` | tested |
| Reset tokens are stored as SHA-256, used once, one unused link per user | `handlerResetPassword`, `replacePasswordTx`, `auth.HashOpaqueToken` | `TestResetTokenLifecyclePG`, `TestForgotPasswordReplaceIsAtomicPG`, `TestHashOpaqueToken` (`internal/auth`) | tested |
| Access JWT 1 h, refresh token 60 days, reset link 1 h | `accessTokenTTL`, `issueTokens`, `handlerForgotPassword` (`handler_auth.go`) | `TestClaimsTokenLifetimesPG` | added |
| Only the SHA-256 of a refresh token is stored | `refresh_tokens.token_hash` | `TestRefreshTokensStoredHashedPG`, `TestRefreshTokenHashMigrationPG` | tested |
| Refresh rotates; a reused token revokes every session of the user, then 401; parallel presentations of one token give one 200, and the rest are reuse (§12) | `handlerRefresh`, `respondUnclaimableRefresh` | `TestRefreshReuseEndsAccessTokensPG`, `TestRefreshReuseBumpFailureIs500PG`, `TestRefreshRollbackKeepsTokenPG`, `TestHandlerRefresh`, `TestInvariantRefreshReuseSequencePG`, `TestInvariantConcurrentRefreshSameTokenPG` | added (invariant) |
| Sign out revokes that refresh token only; the access token lives until `exp` | `handlerRevoke` | `TestLogoutKeepsAccessTokenUntilExpiryPG`, `TestHandlerRevoke` | tested |
| A password reset or first-login change ends every session, access tokens and earlier reset links included | `replacePasswordTx`, `middlewareAuth` (`tv`) | `TestPasswordChangeRevokesAccessTokensPG`, `TestPasswordChangeOldRefreshIsUnknownPG`, `TestPasswordChangeEndsPendingResetLinksPG`, `TestPasswordWritesAtomicPG` | tested |
| A login racing a reset or reuse revocation gets 401 and creates no session | `handlerLogin`, `handlerChangeInitialPassword` | `TestLoginAfterConcurrentRevocationPG`, `TestChangeInitialPasswordAfterConcurrentResetPG` | tested |
| Auth endpoints answer 429 per IP in three classes and per email; unknown emails count like known ones; forgot over the per-email limit is the same 200 with no mail | `middleware_rate_limit.go` | `TestAuthRateLimitPG`, `TestMiddlewareAuthRateLimit` | tested |
| The role is read from the database on every request | `middlewareAuth` | `TestDemotedUserLosesRoleAtOncePG` | tested |
| The bootstrap admin and users created by an admin must change the password at first login (login 403) | `bootstrapAdmin`, `CreateUser` (`requires_password_change = TRUE`) | `TestBootstrapAdmin`, `TestClaimsFirstLoginRequiresPasswordChangePG` | added |
| Migrations create no user | `sql/schema` | `TestClaimsMigrationDefaultsPG` | added |
| The SPA keeps the access token in memory and the refresh token in `sessionStorage` only | `frontend/src/auth/session.ts` | `claims-spa.test.ts` | added |
| The SPA refreshes once on 401 (shared across requests) and clears the session only when refresh is 401; a refused refresh signs the user out at startup and mid-session | `frontend/src/api/client.ts` (`onSessionEnded`), `frontend/src/auth/AuthProvider.tsx` | `client.test.ts` ("reports the ended session once when refresh is unauthorized"), `session-recovery.test.ts` ("ends the session on boot …", "… after boot") | tested |

### Configuration and demo data

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| `ENV=production` refuses a `JWT_SECRET` under 32 bytes, an empty or `*` `CORS_ORIGIN`, and an empty or blank `S3_BUCKET`, before the database is opened | `run`, `validateJWTSecret`, `validateCORSOrigin`, `validateS3Bucket` | `TestValidateJWTSecret`, `TestValidateCORSOrigin`, `TestValidateS3Bucket`, `TestClaimsProductionStartupRefusesWeakConfig` | added (wiring) |
| `SEED_DEMO` is ignored when `ENV=production` | `seedDemo` | `TestSeedDemoIgnoredInProduction` | tested |
| Shutdown waits for background jobs until the deadline, then logs and returns, even without a configured logger | `cfg.shutdown`, `waitBackground` | `TestInvariantShutdownWithoutLogger`, `TestWaitBackground`, `TestShutdownWaitsOnlyAfterCleanServerStop` | added (invariant) |
| The demo lab has 7 accounts, 44 tickets over about 14 days, 3 pending handovers, 4 routing rules, 2 VIP mappings; assigned Open tickets stay within the caps (the junior starts at its cap of three); a restart adds back missing demo tickets and keeps the existing ones | `seed.go` | `TestSeedDemo`, `TestDemoCatalog`, `TestSeedDemoLeavesExistingUserUntouched`, `TestClaimsDemoSeedNumbers` | added |
| `GET /api/livez` answers 200 `OK` without touching the database; `GET /api/healthz` answers 503 when the ping fails | `handlerLiveness`, `handlerReadiness` | `TestLivezDoesNotTouchDatabase`, `TestHandlerReadiness` | added |
| `ENV=production` logs one JSON stream to stdout at Info; other envs log text at Debug; `LOG_LEVEL` overrides the level and an unknown value is an error | `logLevel`, `logOutput`, `newLogHandler` | `TestProductionLogHandler`, `TestDevelopmentLogHandler`, `TestLogLevel`, `TestLogLevelFiltersProduction`, `TestLogOutput`, `TestRunRefusesInvalidLogLevel` | added |
| The metrics `path` label is the route pattern; unmatched requests share the label `unmatched`; a non-standard method is `OTHER` | `routeLabel`, `methodLabel`, `middlewareMetrics` | `TestMetricsPathLabelIsRoutePattern`, `TestMiddlewareMetricsAndEndpoint` | added |
| `active_tickets_count` is the database count, cached 15 s from the end of the query; a failed read keeps the last value; concurrent scrapes run one query | `activeTicketsGauge` | `TestActiveTicketsGauge`, `TestActiveTicketsGaugeConcurrentScrapes`, `TestActiveTicketsGaugeCooldownStartsAfterQuery` | added |
| Replicas that start together on an empty users table create one bootstrap admin | `bootstrapAdmin`, `advisoryLockedTx` | `TestBootstrapAdminConcurrentStartPG` | added |
| An invalid `SMTP_*` combination (including `SMTP_PORT` outside 1-65535) stops startup; the password never appears in logs or errors, and an AUTH error keeps only the reply code | `smtpConfigFromEnv`, `smtpConfig.LogValue`, `smtpMailer.session` | `TestSMTPConfigFromEnv`, `TestSMTPConfigNeverPrintsPassword`, `TestRunRefusesInvalidSMTPConfig`, `TestSMTPAuthFailureDoesNotLeakPassword`, `TestSMTPAuthErrorDropsServerText` | added |
| Kubernetes runs with `ENV: production` and `SEED_DEMO: "0"`, keeps `/metrics` off the HTTPRoute, and isolates ML with NetworkPolicies | `k8s/` | none (CI validates the rendered manifests against the schemas with kubeconform but does not apply them) | limitation |

### Access rules

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| Staff read any live ticket; the list for junior and mid is own, assigned, and unassigned Open | `hasTicketAccess`, list queries | `TestRBACMatrixPG`, `TestTicketListFilters` (`internal/database`, every filter per list scope) | tested |
| Junior and mid cannot comment or attach before they are assigned (403) | `canWorkTicket`, `loadActiveTicketWithAccess` | `TestRBACMatrixPG` ("visible but not workable"), `TestHandlerCommentsCreateBeforeAssign`, `TestHandlerAttachmentsCreateBeforeAssign` | tested |
| Trash, restore, and permanent delete: creator or senior+; a junior assignee who does not own the ticket gets 403 | `canDeleteTicket` | `TestRBACMatrixPG`, `TestCanDeleteTicket` | tested |
| Bulk trash, restore, and delete are a loop of single calls; one 403 does not undo the others | `frontend/src/tickets/bulk.ts`, per-ticket handlers | `ticket-bulk.test.ts`, `TestClaimsBulkTrashIsIndependentPG` | added (server side) |
| There is no bulk endpoint that skips `canDeleteTicket` | `SetupRouter` | `TestRBACMatrixCoversEveryRoute` (every route needs matrix rows) | tested |
| Senior+ manage SLA, business hours, and routing; only admins change role limits, users, and VIP mappings | `SetupRouter` gates | `TestRBACMatrixPG` | corrected (README said seniors manage role limits) |
| Analytics overview is senior+; assigned Open counts as in progress, trashed tickets are left out | `GetTeamStats` | `TestRBACMatrixPG`, `TestClaimsAnalyticsInProgressPG` | added |
| Nobody changes their own role; demotion to client is 409 while the user has active tickets | `handlerUsersUpdateRole` | `TestRBACMatrixPG`, `TestDemoteUserWithActiveTicketsPG`, `TestDemotionWaitsForAssigneeLockPG` | tested |
| Only staff can be assignees (rules, VIP, force-assign, handover target) | `isStaffRole` | `TestAssigneeMustBeStaffWritePG`, `TestAutoRouteSkipsNonStaffPG`, `TestHandoverTargetDemotedPG` | tested |

### Workload, routing, and SLA

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| Default caps: junior 3, mid 5, senior 10, admin 999 | migration `006` | `TestClaimsMigrationDefaultsPG` | added |
| Cap check and assignment in one transaction under `LockUserForUpdate`; concurrent assignments never exceed the cap; `withTx` fails closed; a staff role without a `role_settings` row is 500 | `lockAndCheckUserLimit`, `checkUserLimit` (`errRoleLimitMissing`), `withTx` | `TestCapExceededIsConflictPG`, `TestRestoreWaitsForAssigneeLockPG`, `TestHandoverAcceptReadsTicketAfterAssigneeLockPG`, `TestWithTxFailsClosed`, `TestInvariantCapHoldsUnderConcurrentAssignPG`, `TestHandoverAcceptCapRacePG`, `TestInvariantMissingRoleLimitIsServerErrorPG` | added (invariant) |
| Claim is `UPDATE … WHERE assigned_to IS NULL`; losing the race is 403 and never overwrites | `AssignTicket`, `handlerTicketsAssign` | `TestLifecycleAuthorizationOrderPG` ("assign already assigned stays 403"), `TestHandlerTicketsAssign`, `TestInvariantClaimRaceOneWinnerPG` | added (invariant) |
| "A cap refusal is 409" on every assignment path | `respondUserLimit`, `selectAutoAssignee`, `restoreTicketTx` | `TestCapExceededIsConflictPG`, `TestRestoreRespectsCapPG`, `TestHandlerTicketsCreateAutoRouting` | corrected: 409 on claim, force-assign, handover; auto-route falls through, restore comes back unassigned |
| VIP mapping wins over routing rules, still under the cap; a category+subcategory rule wins over a category-only rule | `selectAutoAssignee`, `GetAllRoutingRules` | `TestHandlerTicketsCreateAutoRouting`, `TestRoutingPrecedencePG`, `TestGetAllRoutingRulesOrder` (`internal/database`) | tested |
| Default business hours are Mon-Fri 09:00-17:00, `Europe/Warsaw` | migration `017`, `sla.ParseConfig` | `TestParseConfigDefaults` (`internal/sla`), `TestClaimsMigrationDefaultsPG` | added |
| Suspend pauses the clock; resume keeps the remaining business time and never moves the deadline earlier; business days are stepped by calendar date across DST; the write is a compare-and-set on `suspended_at` and `sla_deadline` | `sla.ExtendDeadlineAfterPause`, `nextBusinessDayStart`, `deadlineAfterSuspend` | `TestExtendDeadlineAfterPauseAcrossWeekend`, `TestPropertyBusinessDurationBetween`, `TestPropertyBusinessDurationAdditive`, `TestPropertyBusinessDurationZeroOutsideWindow`, `TestPropertyAddBusinessDuration`, `TestPropertyExtendDeadlineAfterPause`, `TestExtendDeadlineAfterPauseNeverShortens`, `TestBusinessHoursAroundDSTDayLength` (`internal/sla`), `TestHandlerTicketsResume`, `TestSuspendedAtCompareAndSet` (`internal/database`), `TestHandlerTicketsForceAssignSuspendedAtCAS`, `TestHandlerHandoversAdminReassignPreservesSLA`, `TestSLADeadlineCASAfterSuspendResumePG`, `TestPauseExtendsDeadlineInBusinessTimePG` | added (invariant) |
| An SLA policy change rewrites the deadline only of tickets that are still unassigned and non-terminal at the update; one claimed or resolved after the list keeps its deadline | `recalculateUnassignedTicketSLAs`, `UpdateTicketSLADeadline` | `TestSLAPolicyChangeSkipsTicketsChangedAfterListPG`, `TestConditionalUpdateGuards` (`UpdateTicketSLADeadline` rows) | added (the update used to match any live ticket; fixed) |
| A handover whose ticket was hard-deleted after the handover was read is 409, not 500 | `forceAssignHandoverTicket` (`errHandoverAssignmentChanged`) | `TestHandoverTicketDeletedAfterReadPG` | added (invariant) |

### Lifecycle, trash, audit, mail

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| `Open` → `Solved` → `Client Approved` → `Closed`, each step only from the previous one; any other step is 409 and leaves the status unchanged | handler pre-checks, `tickets.sql` guards | `TestClaimsLifecycleAndAuditPG`, `TestLifecycleAuthorizationOrderPG`, `TestConditionalUpdateGuards` (`internal/database`) | added (full chain, every refused step) |
| Two responses to one handover, or trash, restore, and permanent delete racing on one ticket: the request that loses is 409 and leaves what the winner wrote | `handlerHandoversRespond`, trash handlers, `UpdateHandoverStatus` and `deleted_at` guards | `TestHandoverRespondRacePG`, `TestTrashRestoreRacePG`, `TestHandoverStatusGuards` (`internal/database`) | added |
| Trash keeps a ticket 30 days, then the purge deletes it with its comments and audit rows | `purgeExpiredTrash`, `DeleteTicket` | `TestClaimsTrashPurgePG`, `TestDeleteTicketOnlyRemovesTrashed` (`internal/database`) | added |
| Restore with the assignee at cap or no longer staff brings the ticket back unassigned | `restoreTicketTx` | `TestRestoreRespectsCapPG` | tested |
| "Immutable `audit_logs` per ticket action" | `audit.go`, handlers | `TestClaimsLifecycleAndAuditPG`, `TestClaimsAuditHasNoUpdateOrDeleteQuery`, `TestHandlerHandoversCreate` | corrected: append-only in the application, best-effort, deleted with the ticket; a handover request now writes `TICKET_HANDOVER_REQUESTED` (it wrote nothing before) |
| "Claim and accepted handover mail the new assignee" | `notifyAssigned`, `notifyAssignedID` skip the actor | `TestClaimsTicketMailPG`, `TestHandlerTicketsAssignTicketMail` | corrected: a claim and a handover accepted by its addressee send no mail |
| Auto-route, force-assign, and a senior's handover accept or reassign mail the new assignee; a comment mails the other party; the actor never gets mail; suspend, resume, handover request, resolve, approve, close, and trash send none | `mailer.go`, handlers | `TestClaimsTicketMailPG`, `TestNotifyAssignedSkipsUnassignedAndSelf`, `TestNotifyCommentSkipsSelf` | added |
| An SMTP error is logged and the write stands; without `SMTP_HOST` nothing is sent | `notifyUserTicket`, `sendPasswordResetMail` | `TestClaimsTicketMailPG`, `TestHandlerForgotPassword`, `TestNotifyAssignedIDSkipsSelfAndNilMailer` | tested |
| The trash purge runs on one replica at a time (Postgres advisory lock), each pass is bounded by 10 min, it stops between tickets on shutdown, the lock and its connection are released after a normal or cancelled pass, and `run` waits for the loop before closing the database | `purgeExpiredTrash`, `tryAdvisoryLock`, `runTrashPurgeEvery`, `startTrashPurgeLoop` | `TestTrashPurgeRunsOnOneReplicaPG`, `TestPurgeExpiredTrashStopsWhenContextEnds`, `TestTrashPurgeLoopUsesLoopContext`, `TestPurgeExpiredTrashPassHasTimeout`, `TestStartTrashPurgeLoopStopWaits`, `TestTrashPurgeReleasesLockPG` | added |
| `SMTP_TLS=starttls` requires STARTTLS, `tls` dials TLS, `none` never upgrades, empty upgrades when offered; the certificate is verified; a send ends with its context (a cancel closes the connection at once) or after 30 s | `smtpMailer.send`, `smtpMailer.session` | `TestSMTPStartTLSRequiredAuthenticatesOverTLS`, `TestSMTPStartTLSRequiredFailsWhenNotOffered`, `TestSMTPImplicitTLS`, `TestSMTPNoneSkipsOfferedStartTLS`, `TestSMTPUnsetTLSKeepsOpportunisticBehaviour`, `TestSMTPVerifiesServerCertificate`, `TestSMTPSendHonoursContextDeadline`, `TestSMTPSendHonoursContextCancel`, `TestSMTPSendHasDefaultTimeout` | added |

### Attachments and headers

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| JPEG, PNG, WEBP only, detected from the bytes; other extensions 415; one file per request; at most 20 per ticket (409); over the size limit 413; `MAX_UPLOAD_SIZE_BYTES` 1 to 10485760 | `upload_policy.go`, `createAttachmentCapped`, `validateGlobalSetting` | `TestUploadValidationPG`, `TestAttachmentCapWiringPG`, `TestAttachmentCapLockPG`, `TestInputValidationPG/settings` | tested |
| Downloads are `nosniff`, `inline` only for the three image types | `handlerAttachmentFile` | `TestHandlerAttachmentFileHeaders` | tested |
| `S3_BUCKET` switches the store to S3; the default is `./uploads` (outside `ENV=production`, see Configuration) | `blob.NewStore` | `TestNewStoreEmptyBucketUsesDir`, `TestNewStoreWithBucketUsesS3`, `TestNewStoreBucketRequiresKeys` (`internal/blob`) | tested |
| Security headers on every `/api` response | `middlewareSecurityHeaders` | `TestAPISecurityHeaders` | tested |

### ML and the SPA

| Claim | Code | Tests | Status |
| --- | --- | --- | --- |
| The classifier is TF-IDF + Multinomial Naive Bayes, with no LLM dependency | `service-ml/app/model.py` | `test_shipped_model_is_tfidf_and_multinomial_nb`, `test_no_llm_dependency` | added |
| Trained on 1227 labelled rows; the shipped `model.pkl` knows exactly the dataset labels | `app/data/data.csv`, `model.pkl` | `test_dataset_has_the_readme_row_count`, `test_shipped_model_knows_exactly_the_dataset_labels` | added |
| `model.pkl` is what training on `data.csv` produces (TF-IDF with English stop words); without the file the service trains from the dataset at start | `build_and_train_model`, `TicketClassifier` | `test_shipped_model_matches_a_fresh_retrain`, `test_missing_model_file_trains_from_the_dataset`, `test_train_model` | added |
| The category comes from the title and the description together | `categorize_ticket` | `test_description_drives_category_when_title_is_neutral` | added |
| Category confidence under 0.40 returns `Other`; subcategory under 0.15 is omitted | `select_category` | `test_categorize_unknown_fallback`, `test_category_threshold_boundary`, `test_subcategory_threshold_boundary` | added (boundaries) |
| `/metrics` counts each categorize call by status (`ok`, `error`) with its duration; a model error is 500 | `categorize_ticket` | `test_metrics_count_successful_categorize`, `test_categorize_error_returns_500_and_counts_error` | added |
| ML logs are one JSON object per line, extra fields included | `JsonFormatter` | `test_json_formatter_emits_parseable_line_with_extra` | added |
| ML spans go over OTLP gRPC as service `remedylog-ml`; `OTEL_SDK_DISABLED=true` turns export off | `build_tracer_provider` | `test_tracing.py` | added |
| Held-out category accuracy is at least 65% | model | `test_heldout_category_accuracy` | tested |
| ML input is 1-255 / 1-4000 characters (422, including an empty or missing field); the API truncates to those limits first | `TicketRequest`, `handlerTicketsSuggestCategory` | `test_categorize_rejects_invalid_payload`, `TestSuggestCategoryMLInput` | tested |
| An ML error or outage makes the suggestion 503; ticket create never calls ML | `handlerTicketsSuggestCategory`, `handlerTicketsCreate` | `TestHandlerTicketsSuggestCategory`, `TestClaimsMLOutagePG` | added |
| Ticket create, the SPA form, and the ML labels use the same category tree | `ticketCatalog`, `frontend/src/tickets/catalog.ts`, `data.csv` | `TestClaimsCatalogMatchesMLAndSPA`, `TestClaimsMLSuggestionCreatePG` (the suggested pair, posted unchanged, is stored) | added |
| The queue polls every 20 s while the tab is visible; a failed poll keeps the rows | `queuePollMs`, `HomePage.tsx` | `claims-spa.test.ts`, `ticket-metrics.test.ts` | added (interval) |
