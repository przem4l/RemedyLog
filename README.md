<p align="center"><img src="docs/images/readme-banner.svg" alt="RemedyLog: tickets that know where they belong" width="100%"></p>

<p align="center">
  <a href="https://github.com/przem4l/remedylog/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/przem4l/remedylog/actions/workflows/ci.yaml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg"></a>
</p>

RemedyLog is an ITSM helpdesk: a Go API, a small Python classifier (TF-IDF + Naive Bayes, not an LLM), and a React console that route tickets, enforce business-hours SLAs, and keep technician workload under a hard cap.

```mermaid
flowchart LR
  Browser["Browser :8081"] --> FE[React frontend]
  FE --> API["Go API :8080"]
  API --> DB[(PostgreSQL)]
  API --> ML["Python ML :8000"]
  API --> Mailpit["Mailpit SMTP :1025"]
  API --> OTEL[Jaeger]
  API --> Prom[Prometheus]
  Prom --> Graf[Grafana]
```

## Motivation

I built RemedyLog to practice backend rules that need to hold under concurrent requests. Tickets get category suggestions and routing before a technician opens them. SLA clocks count business hours and preserve remaining time across suspension. Assignment locks the technician's database row so concurrent requests cannot bypass the workload cap.

The React console makes those rules available through a complete ticket workflow. Docker Compose provides a local demo with seeded accounts, mail, metrics, and tracing; Kubernetes manifests provide a separate deployment path.

## Quick Start

The shortest path is Docker Compose. You need Git, Docker, and the Docker Compose plugin. Copy the development configuration before starting the services:

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
docker compose up --build -d
```

Then open **[http://localhost:8081](http://localhost:8081)** — that is the React console. Compose also starts the Go API (`8080`), PostgreSQL (`5433`), Mailpit (`8025`), Prometheus (`9090`), Grafana (`3000`), and Jaeger (UI `16686`, OTLP `4317` gRPC and `4318` HTTP). Goose migrations run as a one-shot service before the API comes up. The ML process stays on the compose network (no host port); the API talks to it internally. SMTP stays internal (`mailpit:1025`); only the Mailpit UI is published. Every published port binds to `127.0.0.1`; set `HOST_BIND_ADDR=0.0.0.0` in the root `.env` to bind all interfaces. The default credentials (Postgres `password`, Grafana `admin` / `admin`) are lab defaults meant for loopback. Opening the SPA from another machine also needs the `VITE_API_URL` build arg and the backend `PUBLIC_URL` in `docker-compose.yml` to name a host that machine can reach. After a force-assign, an auto-route, a handover accepted or reassigned by a senior, or a comment, the same inbox at **[http://localhost:8025](http://localhost:8025)** shows those notices — not only password-reset mail.

Health checks:

```bash
curl http://localhost:8080/api/healthz
curl http://localhost:8080/api/livez
curl http://localhost:8081/
```

`/api/healthz` pings Postgres and answers 503 when it is unreachable; the Compose healthcheck and the Kubernetes readiness probe use it. `/api/livez` answers 200 `OK` without touching the database; the Kubernetes liveness probe uses it, so a database outage does not restart the API pods.

### Local lab (`SEED_DEMO`)

Compose sets `SEED_DEMO=1`. On API startup (and only then, never when `ENV=production`) that loads seven `*@ghost.local` accounts, 44 `[demo]` tickets stamped across about 14 days, three pending handovers, four routing rules, and two VIP mappings. Assigned Open tickets stay under the role caps (junior 3, mid 5, senior 10). Restarting the API inserts any missing demo titles and restamps demo dates so Analytics is filled. The password is the local part of the email:

| Login | Password | Role |
| --- | --- | --- |
| `admin@ghost.local` | `admin` | admin |
| `senior@ghost.local` | `senior` | senior |
| `mid@ghost.local` | `mid` | mid |
| `junior@ghost.local` | `junior` | junior |
| `client@ghost.local` | `client` | client |
| `client2@ghost.local` | `client2` | client |
| `client3@ghost.local` | `client3` | client |

Start as **`senior@ghost.local` / `senior`**: open the queue (`[demo]` tickets, including unassigned Open), Analytics (live Overview / Capacity / Inbox; 14-day Categories and Volume), a technician account from Capacity, Handovers (pending), and Settings (routing and VIP already populated). Switch to `client@ghost.local` to create a ticket, and to `mid@ghost.local` to open an unassigned ticket (read-only until claim), then claim it and request a handover. The seeded junior already holds three open tickets, its cap, so a claim as `junior@ghost.local` returns 409 until one of them is resolved. Extra clients exist so VIP and owner mix can be tested.

On a fresh database, migrations do not create users. With `SEED_DEMO` disabled, set both `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` to create the first administrator at API startup. Bootstrap only runs when the users table is empty and validates the password against the API policy. The count and the insert run in one transaction under a Postgres advisory lock, so replicas that start together create one admin; the others log `bootstrap skipped: users exist`. The first login requires **Update password**. `POST /api/users` requires an existing admin, so the UI cannot create the first account.

Kubernetes keeps `SEED_DEMO: "0"`. Users created later in Settings must **Update password** on first login.

### Demo walkthrough

1. Sign in as `senior@ghost.local`. Browse the queue, filter Inbox / Paused / Breached, and open a seeded ticket.
2. Open Analytics. Overview, Capacity, and Inbox show the current state; changing the date range affects Categories and Volume. Open a technician account from Capacity.
3. Sign in as `client@ghost.local`. Create a ticket, request a category suggestion, and attach an image. You can override the suggested category.
4. Sign in as `mid@ghost.local` (four of five open tickets after the seed). Open an unassigned ticket, claim it, add a comment, suspend/resume it, and request a handover to another technician. Accept the handover from that technician's account. Role caps can block a claim or transfer: `junior@ghost.local` starts at its cap of three, so its claim returns 409.
5. Complete a ticket through resolve, client approval, and close (close is senior+). As its creator or senior+, move a ticket to Trash and restore it.
6. Open Mailpit to inspect assignment/comment mail or complete a password reset (a self-claim sends no mail; auto-route, force-assign, a handover accepted or reassigned by a senior, and comments do). Then use the [observability walkthrough](#observability-walkthrough) to inspect the requests behind the demo.

### Screenshots

Taken from the seeded Compose demo at 1440 px wide.

![Ticket queue signed in as senior, listing seeded demo tickets with the All, Mine, Inbox, Paused, and Breached filters](docs/images/screenshot-queue.png)

The queue as `senior@ghost.local`.

![Ticket detail with SLA chips above the comment thread](docs/images/screenshot-ticket.png)

A ticket with its SLA chips and comment thread.

![Analytics page for a senior with the Overview, Capacity, Inbox, and Categories sections](docs/images/screenshot-analytics.png)

Analytics as senior: Overview, Capacity, Inbox, and 14-day Categories.

## Usage

### Console

The console uses a dark layout with role-aware navigation.

| Area | Behavior |
| --- | --- |
| Queue | All / Mine / Inbox / Paused / Breached, search, filters, and bulk trash (rows offer a checkbox only when you created the ticket or are senior+). Polls every 20 seconds while the tab is visible; failed polls preserve existing rows. |
| Ticket | Comments, image attachments, claim, suspend/resume, handovers, and resolve/approve/close. Junior+ may read live tickets; writing the thread requires creator, assignee, or senior+. |
| Trash | Restore or permanently delete individual tickets or a selection. Creator or senior+ only; each bulk call succeeds or fails independently. |
| Analytics | Senior+. Live Overview, Capacity, and Inbox; date-filtered Categories and Volume. Capacity links to technician accounts. |
| Settings | Senior+ manage SLA, business hours, the upload size limit, and routing, and see role limits read-only. Admins also change role limits and manage users and VIP mappings. |
| Account | Profile, workload, tickets, technician activity, password change, and sign out. Login includes first-login password change and password recovery. |

### Platform

| Piece | What it does |
| --- | --- |
| **Category suggest** | `scikit-learn` TF-IDF + Multinomial Naive Bayes on 1227 labeled helpdesk rows — a classifier, not an LLM. Suggests category/subcategory before create; the client can accept or override. Weak scores fall back to `"Other"`. Tests keep a held-out set (phrases absent from `data.csv`) at ≥65% category accuracy. |
| **Auto-routing & VIP** | Category/subcategory rules assign a technician. VIP client→technician mappings win, still subject to workload limits. |
| **SLA** | Deadlines from `sla_settings` counted in business hours (default Mon–Fri 09:00–17:00, `Europe/Warsaw`). Suspend pauses the clock; resume keeps **remaining** business time. |
| **Workload & RBAC** | Five roles (`client`, `junior`, `mid`, `senior`, `admin`) with concurrent-ticket caps (defaults junior 3, mid 5, senior 10, admin 999). Assign, force-assign, VIP/auto-route, handover accept, and restore from trash check the cap in a transaction. A cap refusal is 409 on claim, force-assign, and handover; auto-route then tries the next candidate or leaves the ticket unassigned, and restore brings the ticket back unassigned. Only staff (junior+) can be assignees. |
| **Handovers** | Formal transfer: request → accept/reject, with senior+ admin resolve. |
| **Lifecycle** | `Open` → `Solved` → `Client Approved` → `Closed`. Analytics treats assigned `Open` as in progress. The creator or senior+ can move a ticket to trash (30 days, then purge) or restore it. |
| **Audit** | Append-only `audit_logs` (no API or query updates or deletes a row) for each ticket action: create, auto-route, claim, unassign, force-assign, suspend, resume, comment, attachment, handover request and outcome, resolve, approve, close, trash, restore. Rows are written after the change, best-effort, and are deleted with the ticket on permanent delete or purge. |
| **Auth** | JWT access (1h, memory) + rotating refresh tokens (60d, `sessionStorage`; the database stores only their SHA-256). Reload keeps the session; closing the tab signs you out. Sign out revokes that refresh token only; the access token in memory is dropped by the SPA but stays valid until it expires (at most 1h). A password reset or first-login change ends every session at once, access tokens included, and makes any reset link mailed before it invalid. Auth endpoints answer 429 `Too many requests` per client IP in three separate classes (login and change-password; forgot and reset; refresh and sign out), plus a per-email limit on login and change-password that treats unknown emails exactly like known ones. Over the forgot-password per-email limit the answer is the same 200, with no mail. Behind a reverse proxy set `TRUSTED_PROXY_CIDRS` (see [Kubernetes](#kubernetes)). `GET /api/password-policy` is public; the SPA checklist uses that JSON. |
| **Ticket mail** | After a successful write (not inside the cap+assign lock): create that auto-assigns (VIP/rule), force-assign, and a handover accepted or reassigned by a senior mail the **new assignee**; a comment mails the other party (client ↔ assignee). The actor never gets mail for their own action, so a claim and a handover accepted by its addressee send none. SMTP failure is logged; the ticket still saves. No `SMTP_HOST`: the API still starts and sends nothing. Compose: open **[http://localhost:8025](http://localhost:8025)**. There is no mail on suspend, trash, or close. |
| **Attachments** | JPEG/PNG/WEBP only, detected from the file bytes; a name with another extension (`.exe`, `.svg`, `.html`, …) is refused (415). One file per request, at most 20 per ticket (409). The size limit is the global setting `MAX_UPLOAD_SIZE_BYTES` (default 5242880, i.e. 5 MiB, from migration `009`; senior+ change it in Settings within 1 to 10485760, i.e. 10 MiB); a larger file is 413. It is a database row, not an environment variable. Default store is the local folder `./uploads`. Set `S3_BUCKET` (plus endpoint/keys) and bytes go to an S3-compatible bucket instead — same UI. Compose default `up` stays on the folder, mounted from the named volume `uploads_data` at `/app/uploads`, so rebuilding or recreating the API keeps attachments and `docker compose down -v` deletes them. Optional SeaweedFS: `docker compose --profile seaweed -f docker-compose.yml -f docker-compose.seaweed.yml up --build -d` (S3 at `http://localhost:8333`). Stop it with `docker compose --profile seaweed down`; a plain `down` skips profile services, so `remedylog-seaweed` keeps running and the network cannot be removed. The container name is fixed, so a later `--profile seaweed up` from another Compose project or checkout fails with a name conflict (the same project reuses the container). |
| **Forgot password** | Same 200 for every email (no enumeration). Tokens are SHA-256, 1h TTL, one unused token per user. The JSON never includes `reset_token`. Locally Compose sends a plaintext mail through Mailpit; open **[http://localhost:8025](http://localhost:8025)** and follow `/reset-password?token=…`. The token write and the mail run after the response, so known and unknown emails answer the same way; SMTP errors are logged only. Production (`k8s` ConfigMap `ENV: production`) has no Mailpit; without `SMTP_HOST` the API still starts and still never returns the token. |

SLA remaining time on resume, the assign cap transaction, and refresh-token reuse are spelled out in [`docs/design.md`](docs/design.md) — do not “simplify” those paths without reading it.

### Observability

Prometheus, Grafana, and Mailpit are **Compose only**. They are not in [`k8s/`](k8s/). On the cluster you get Jaeger and in-cluster `/metrics` (not on the HTTPRoute).

API logs: with `ENV=production` one JSON stream on stdout at Info level, no log file; otherwise text on stderr (colored on a terminal) at Debug level. `LOG_LEVEL` (`debug`, `info`, `warn`, or `error`, any case) overrides the level; any other value stops the API at startup.

| Piece | Compose | Kubernetes |
| --- | --- | --- |
| Prometheus | [http://localhost:9090](http://localhost:9090) | — |
| Grafana | [http://localhost:3000](http://localhost:3000) — `admin` / `admin` (set `GRAFANA_ADMIN_PASSWORD` in `.env` to change the password; it applies when Grafana first creates its volume). Datasource Prometheus is provisioned; home dashboard **RemedyLog** (API HTTP rate/latency, ML `ml_categorize_*`, Go goroutines, process RSS). | — |
| Mailpit | [http://localhost:8025](http://localhost:8025) — reset mail **and** ticket notices (assignment by someone else, comment). SMTP is inside the compose network. | — (no `SMTP_HOST`; forgot-password still 200, no token in JSON; ticket mail is skipped) |
| Jaeger | [http://localhost:16686](http://localhost:16686) | `k8s/jaeger.yaml` |
| `/metrics` | [http://localhost:8080/metrics](http://localhost:8080/metrics) | cluster-internal (not on the HTTPRoute) |
| `/debug/pprof/` | senior+ on the API | cluster-internal, senior+ |

#### Observability walkthrough

The Prometheus datasource and the **RemedyLog** dashboard are provisioned from [`grafana/`](grafana/). No manual dashboard setup is needed. The dashboard contains HTTP request rate, HTTP p95 latency, HTTP 5xx rate, active tickets, ML categorize rate and p95 latency, Go goroutines, and process RSS.

1. Start Compose and open [Prometheus targets](http://localhost:9090/targets). Check that `remedylog_backend` and `remedylog_ml` are `UP`. Scrapes run every 15 seconds.
2. Use the console for a few minutes: browse tickets, request category suggestions, claim a ticket, and post comments. Demo seed data populates application Analytics; Prometheus records traffic and process metrics after startup.
3. Open the [RemedyLog dashboard](http://localhost:3000/d/remedylog) with `admin` / `admin`, select the last 15 minutes, and refresh. Rate and p95 panels use five-minute windows and need multiple scrapes. **HTTP 5xx rate** and **ML categorize rate** show 0 while their target is up and idle, and a gap when the backend or ML service is down or not scraped (up to five minutes later if it served requests just before). **ML categorize latency p95** stays empty until category requests have been made.
4. Open [Jaeger](http://localhost:16686), find a recent request, and inspect its spans. A category suggestion exercises the API-to-ML path.

For a recorded demo, show request rate, API/ML latency, and one trace while explaining the actions that produced them. These observations describe local demo traffic; they are not a load-test result or a production SLA guarantee.

### CI / CD

Pushes and PRs to `main` run [`.github/workflows/ci.yaml`](.github/workflows/ci.yaml): `scripts/check-versions` (job `versions`), Go tests + fmt/vet/staticcheck/gosec, Python pytest + black/flake8, frontend Vitest + Prettier + ESLint + `tsc`. The setup steps read the Go, Node, and Python versions from `backend-core/go.mod`, `frontend/.nvmrc`, and `service-ml/.python-version`.

Base images in the three Dockerfiles are pinned as tag@digest. [`.github/dependabot.yml`](.github/dependabot.yml) checks them monthly and opens one grouped PR per Dockerfile directory. A Go, Node, or Python tag bump must change the `toolchain` line in `go.mod`, `.nvmrc`, or `.python-version` in the same PR, or the `versions` job fails.

After a green CI on `main`, [`.github/workflows/cd.yaml`](.github/workflows/cd.yaml) builds and pushes:

- `DOCKER_USERNAME/remedylog-backend:<VERSION>` + `:latest` + `:<git-sha>`
- `DOCKER_USERNAME/remedylog-ml:<VERSION>` + `:latest` + `:<git-sha>`
- `DOCKER_USERNAME/remedylog-frontend:<VERSION>` + `:latest` + `:<git-sha>`

`<VERSION>` is the SemVer in the root [`VERSION`](VERSION) file (currently `0.11.0`). CD stops at the registry; it does not apply `k8s/` or roll the cluster. Manifests pin that same SemVer (`przem4l/remedylog-backend:0.11.0`, `…-ml:0.11.0`, `…-frontend:0.11.0`) — not `:latest`. Apply [`k8s/`](k8s/) yourself after a push. Required GitHub secrets: `DOCKER_USERNAME`, `DOCKER_PASSWORD`.

### Kubernetes

Manifests live in [`k8s/`](k8s/). You need a cluster with Gateway API (Envoy Gateway or compatible) and a CNI that enforces NetworkPolicies.

**1. Secrets**

```bash
cp k8s/secrets.example.yaml k8s/secrets.yaml
# edit JWT_SECRET, Postgres password, DATABASE_URL, and S3_* (must match k8s/seaweed.yaml)
# optional: BOOTSTRAP_ADMIN_EMAIL + BOOTSTRAP_ADMIN_PASSWORD (empty users table only)
kubectl apply -f k8s/namespace.yaml
kubectl apply -f k8s/secrets.yaml
```

Do **not** commit `k8s/secrets.yaml` (gitignored). There is no demo seed on the cluster (`SEED_DEMO: "0"`). `TRUSTED_PROXY_CIDRS` in the ConfigMap (`10.244.0.0/16`, the kind pod network) names the Envoy Gateway pods whose `X-Forwarded-For` the API trusts for the client IP; set it to the pod CIDR of your cluster, or every client shares one rate-limit bucket. Compose leaves it empty because the API is published directly. If the database has no users after migrate, set both bootstrap keys in the secret (password rules are the same as in the API), restart the backend Deployment, log in, and **Update password**. Leave the keys blank to skip. An existing `secrets.yaml` without those keys still starts the pod (`optional: true`). Mail is off on the cluster by default. To send it, set `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, and `SMTP_FROM` in the ConfigMap, put relay credentials (if any) in the optional `SMTP_USERNAME` and `SMTP_PASSWORD` secret keys, and enable the commented SMTP example in `backend-egress` (`k8s/networkpolicy.yaml`) with the relay's address and port.

**2. Config, data plane, migrations, workloads**

```bash
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/jaeger.yaml
kubectl apply -f k8s/db-statefulset.yaml -f k8s/db-service.yaml
kubectl apply -f k8s/db-backup.yaml
kubectl apply -f k8s/seaweed.yaml
kubectl apply -f k8s/backend-uploads-pvc.yaml
kubectl apply -f k8s/migrate-job.yaml
kubectl wait --for=condition=complete job/db-migrate -n remedylog --timeout=120s
# If users is empty: fill bootstrap keys in secrets.yaml, kubectl apply -f k8s/secrets.yaml
kubectl apply -f k8s/backend-deployment.yaml -f k8s/backend-service.yaml -f k8s/backend-hpa.yaml
kubectl apply -f k8s/ml-deployment.yaml -f k8s/ml-service.yaml -f k8s/ml-hpa.yaml
kubectl apply -f k8s/frontend-deployment.yaml -f k8s/frontend-service.yaml
kubectl apply -f k8s/networkpolicy.yaml -f k8s/pdb.yaml
```

Goose is a one-shot Job (`db-migrate`), not an initContainer on every backend replica. After a schema change:

```bash
kubectl delete job db-migrate -n remedylog --ignore-not-found
kubectl apply -f k8s/migrate-job.yaml
kubectl wait --for=condition=complete job/db-migrate -n remedylog --timeout=120s
```

Migration `023` renames `refresh_tokens.token` to `token_hash`, so old API pods break once it runs and new ones break before it. For that upgrade, scale the backend Deployment to 0, run the Job, then apply the new backend image. Rolling `023` back deletes every refresh token, which signs everyone out.

Image tags in the Deployments and migrate Job are the SemVer in [`VERSION`](VERSION) (`0.11.0` now). Bump `VERSION` and these four files together:

- `k8s/backend-deployment.yaml`
- `k8s/ml-deployment.yaml`
- `k8s/frontend-deployment.yaml`
- `k8s/migrate-job.yaml`

Attachments go to in-cluster SeaweedFS (`k8s/seaweed.yaml`, S3 on port 8333) when `S3_BUCKET` is set in `secrets.yaml` (same `S3_*` vars as Compose). Keys in the secret must match the Seaweed ConfigMap identities. Leave PVC `backend-uploads-pvc` in the manifests; unused disk is fine. Do not raise backend replicas while uploads still live on that RWO volume — a second pod will not see (or may not mount) the files. The backend HPA is always `minReplicas: 2` / `maxReplicas: 3` and the PDB `minAvailable: 1` (RollingUpdate already uses `maxUnavailable: 0`), so the manifests assume `S3_BUCKET` is set, as it is in `secrets.example.yaml`. External S3 is the same secret with a different `S3_ENDPOINT` (and NetworkPolicy egress to that endpoint, not `app: seaweed`).

**3. Gateway**

```bash
kubectl apply -f k8s/gateway.yaml -f k8s/httproute.yaml
```

The HTTPRoute sends `/api` to the backend Service and `/` to the frontend. Grafana, Prometheus, and Mailpit are Compose-only — see [Observability](#observability). `/metrics` and `/debug/pprof` stay cluster-internal.

**4. Postgres backup**

Users, tickets, SLA, and VIP live on the `db` StatefulSet (`db-0`, PVC `db-data-db-0`). `k8s/secrets.yaml` is JWT, Postgres login, and optional bootstrap — it is **not** a data backup. Copying that file does not restore a deleted namespace. Attachments are a separate PVC (or S3); this dump is SQL only.

Take a copy (plain SQL from inside the pod; local socket, so no password on the command):

```bash
kubectl exec -n remedylog db-0 -- sh -c \
  'pg_dump -U "$POSTGRES_USER" -d remedylog --no-owner --clean --if-exists' \
  > remedylog.sql
```

Keep `remedylog.sql` off the cluster. To load it back onto the same StatefulSet, stop the API first (the HPA would otherwise bring the pods back):

```bash
kubectl delete hpa backend-hpa -n remedylog
kubectl scale deployment/backend-deployment -n remedylog --replicas=0
kubectl wait --for=delete pod -l app=backend -n remedylog --timeout=60s
kubectl exec -i -n remedylog db-0 -- sh -c \
  'psql -U "$POSTGRES_USER" -d remedylog' < remedylog.sql
kubectl apply -f k8s/backend-deployment.yaml -f k8s/backend-hpa.yaml
```

On an empty new `db-0`, wait until the pod is Ready, restore the same way, then apply backend. Skip `db-migrate` if the dump already has the schema. This lab uses `pg_dump` / `psql`, not a PVC snapshot.

CronJob `db-backup` (`0 2 * * *`; no `timeZone` is set, so 02:00 in the controller's time zone, UTC on most clusters) writes the same dump onto PVC `db-backup-pvc` and keeps the last seven files. That volume is still in the cluster — copy a dump off it if the node dies. Run one now, then pull the file while the job pod is around:

```bash
kubectl create job -n remedylog --from=cronjob/db-backup db-backup-now
kubectl wait --for=condition=complete job/db-backup-now -n remedylog --timeout=120s
POD=$(kubectl get pods -n remedylog -l job-name=db-backup-now -o jsonpath='{.items[0].metadata.name}')
FILE=$(kubectl exec -n remedylog "$POD" -- sh -c 'ls -1t /backup/remedylog-*.sql | head -1')
kubectl cp "remedylog/${POD}:${FILE}" ./remedylog.sql
```

## Repository layout

| Path | Contents |
| --- | --- |
| `backend-core/cmd/api/` | HTTP routes, handlers, middleware, routing, mail, bootstrap, and demo seed |
| `backend-core/internal/` | Auth, business-hours SLA, attachment stores, ML client, and generated database code |
| `backend-core/sql/` | Goose migrations and sqlc query sources |
| `frontend/src/` | React pages, components, API client, domain helpers, and CSS |
| `frontend/tests/` | Vitest tests for client behavior and UI/domain rules |
| `service-ml/app/` | FastAPI service, classifier, training code, and dataset |
| `service-ml/tests/` | API, training, classification, and held-out accuracy tests |
| `grafana/`, `prometheus.yml` | Provisioned dashboard, datasource, and scrape configuration |
| `k8s/` | Deployment, storage, networking, migration, and backup manifests |
| `scripts/` | Local check scripts that mirror CI (`check-versions`, `ci-go`, `ci-ml`, `ci-web`, `ci-gen`, `ci-all`) |
| `docs/` | [`architecture.md`](docs/architecture.md) (components, deployment, flows, trade-offs) and [`design.md`](docs/design.md) (invariants) |

## Scope and limitations

- ML is a small English-language text classifier (TF-IDF with English stop words + Multinomial Naive Bayes), not an LLM. It only suggests a category; the client can override it. The held-out accuracy floor is a test criterion, not a measured production accuracy claim.
- Compose is the reproducible local demo. Its sample credentials and configuration are for local development. Production mode requires a JWT secret of at least 32 bytes, an explicit CORS origin, and demo seed disabled.
- SMTP is optional and best-effort. Without `SMTP_HOST`, password recovery still returns the same response but delivers no mail. With `SMTP_HOST` set, `SMTP_FROM` is required and `SMTP_PORT` (1-65535) defaults to `1025` whatever `SMTP_TLS` is (set `587` or `465` yourself). `SMTP_TLS` is `starttls` (STARTTLS required; the send fails if the server does not offer it), `tls` (implicit TLS), `none` (never TLS), or empty (STARTTLS when the server offers it, else plain text; what Mailpit gets). `SMTP_USERNAME` and `SMTP_PASSWORD` enable AUTH PLAIN; set both or neither. Credentials are never sent unencrypted to a host other than `localhost`, `127.0.0.1`, or `::1`. The server certificate is always verified against `SMTP_HOST` (TLS 1.2 or later). An unknown `SMTP_TLS`, an invalid `SMTP_PORT`, a missing `SMTP_FROM`, only one of the two credentials, or `SMTP_TLS=none` with credentials for a remote host stops the API at startup. Each send is bounded by the caller's context, or 30 s when that context has no deadline. An AUTH failure is logged with the server's reply code only. Locally the server is Mailpit.
- Prometheus, Grafana, and Mailpit are included in Compose only. Kubernetes deployment and registry publication are separate operations; CD does not deploy to a cluster.
- Multiple backend replicas need shared attachment storage such as S3/SeaweedFS. The local upload directory on an RWO volume is unsuitable for that setup.
- CI does not apply the Kubernetes manifests, so their settings (`ENV: production`, `SEED_DEMO: "0"`, NetworkPolicies, `/metrics` kept off the HTTPRoute) are checked only by reading them. The Go tests pin what the API does with those values.
- Behaviour claims and the tests that hold them are listed in [`docs/architecture.md`](docs/architecture.md#13-claims-and-the-tests-that-hold-them).

## Development and checks

Local checks use the versions CI reads: Go 1.27.5 (`toolchain` line in `backend-core/go.mod`), Node.js 26.15.0 (`frontend/.nvmrc`), and Python 3.14.11 (`service-ml/.python-version`). With the default `GOTOOLCHAIN=auto`, an older local `go` downloads Go 1.27.5 on first use; `scripts/ci-go` prints the Go it runs with. `scripts/ci-web` and `scripts/ci-ml` warn when the local Node major or Python minor version differs. Go integration and API end-to-end tests start PostgreSQL through Testcontainers and require a running Docker daemon.

### Clone

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
```

### Tools

Install these versions into `$(go env GOPATH)/bin`. CI installs the same staticcheck and gosec; it does not install sqlc or mockgen. Run `go install` inside `backend-core` so the `toolchain` line in `go.mod` selects the Go that builds the tools; a staticcheck built by an older local Go cannot read the export data of the newer toolchain.

```bash
cd backend-core
go install honnef.co/go/tools/cmd/staticcheck@2026.2.2
go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
go install go.uber.org/mock/mockgen@v0.6.0
cd ..
```

`sqlc` reads `backend-core/sqlc.yaml` and writes `backend-core/internal/database`. `mockgen` runs from the `//go:generate` lines in `internal/database/generate.go` and `internal/mlclient/client.go`. Their versions match the headers of the generated files and `go.uber.org/mock` in `go.mod`.

`scripts/ci-go` fails when the installed staticcheck or gosec is not exactly the version above.

### Check scripts

`scripts/` holds check-only scripts that mirror the jobs in [`.github/workflows/ci.yaml`](.github/workflows/ci.yaml). They do not run formatters in write mode and do not install packages. Run them from any directory:

| Script | What it runs |
| --- | --- |
| `scripts/check-versions` | Fails when a Dockerfile base-image tag differs from the `go.mod` `toolchain` line, `.nvmrc`, or `.python-version`; when a `setup-go`, `setup-node`, or `setup-python` step in `ci.yaml` does not read exactly those files; or when the staticcheck or gosec version in `ci.yaml` differs from the pin in `scripts/ci-go`. |
| `scripts/ci-go` | gofmt check, `go vet`, staticcheck, gosec, `go test -cover`, and a build of `./cmd/api`. Needs Docker for Testcontainers. |
| `scripts/ci-ml` | `black --check`, flake8, and pytest, inside an active virtualenv or `service-ml/.venv`. |
| `scripts/ci-web` | `npm run format:check` (Prettier), `npm run lint` (ESLint), `npm run typecheck` (`tsc --noEmit`), `npm test` (Vitest), and `npm run build`. Needs `frontend/node_modules` from `npm ci`. |
| `scripts/ci-gen` | Regenerates sqlc code and mocks in place, then fails if `backend-core/internal/database` or `backend-core/internal/mlclient` differs from the Git index or has untracked files. CI does not run this step. |
| `scripts/ci-all` | `check-versions`, `ci-gen`, `ci-go`, `ci-ml`, and `ci-web` in that order. |

The build steps in `ci-go` and `ci-web` and the whole of `ci-gen` go beyond what CI checks today.

### Go backend

```bash
cd backend-core
go test -cover ./...
test -z "$(go fmt ./...)"
go vet ./...
staticcheck ./...
gosec -exclude-dir=internal/database ./...
go build -o api ./cmd/api
```

To run the API on the host, start Postgres from Compose and apply migrations (`docker compose up -d db`, then `docker compose up migrate`, which stays in the foreground and returns when goose finishes), and run `go run ./cmd/api` from `backend-core/`. The API loads `./.env` and then `../.env`, each only if it exists. A variable already set in the process environment wins over both files, and `./.env` wins over `../.env`. The root `.env` from `.env.example` already points `DB_URL` at `localhost:5433`. Compose publishes neither the ML service nor Mailpit SMTP to the host, so start the ML service locally for `ML_URL=http://localhost:8000` (`uvicorn app.main:app --port 8000` in `service-ml` with the virtualenv below), and start the API with `SMTP_HOST=` (empty) to skip mail.

### Python ML service

Create the virtualenv with Python 3.14 (`service-ml/.python-version`) explicitly. A newer system `python3` may have no scikit-learn wheels yet.

```bash
cd service-ml
python3.14 -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt -r requirements-dev.txt
python -m pytest
black --check app/ tests/
flake8 app/ tests/ --count --max-line-length=88 --show-source --statistics
```

Retrain by editing `app/data/data.csv` and running `python -m app.train`, which writes `app/data/model.pkl`.

### React frontend

```bash
cd frontend
npm ci
npm test
npx prettier --check .
npx eslint .
npx tsc --noEmit
npm run dev
```

`npm run dev` serves Vite at [http://localhost:5173](http://localhost:5173). With `VITE_API_URL` empty, Vite proxies `/api` to `http://localhost:8080`. Set `VITE_API_URL` to override that target from the browser. Compose frontend stays on [http://localhost:8081](http://localhost:8081) and builds the image with `VITE_API_URL=http://localhost:8080`.

### Pull requests

Fork the repository and open a pull request against `main`. CI must stay green (Go, Python, and frontend jobs).

## License

MIT. See [LICENSE](LICENSE).
