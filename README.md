<h1 align="center">RemedyLog</h1>

<p align="center">
  <a href="https://github.com/przem4l/remedylog/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/przem4l/remedylog/actions/workflows/ci.yaml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg"></a>
</p>

<p align="center"><strong>Tickets that know where they belong.</strong></p>

RemedyLog is an ITSM helpdesk: a Go API, a small Python classifier (TF-IDF + Naive Bayes, not an LLM), and a React console that route tickets, enforce business-hours SLAs, and keep technician workload under a hard cap.

```mermaid
flowchart LR
  Browser["Browser :8081"] --> FE[React frontend]
  FE --> API["Go API :8080"]
  API --> DB[(PostgreSQL)]
  API --> ML["Python ML :8000"]
  API --> Mailpit["Mailpit :8025"]
  API --> OTEL[Jaeger]
  API --> Prom[Prometheus]
  Prom --> Graf[Grafana]
```

## Motivation

A support queue fails in three boring ways: the ticket lands in the wrong bucket, the clock keeps ticking after someone parked the work, and one technician eats the entire pile. I wanted a system that treats those as product rules, not afterthoughts — category and VIP routing before a human even opens the ticket, SLA math in **business hours** (pause on suspend, resume with remaining time), and concurrent-work limits that refuse the next assign.

RemedyLog is that stack: JWT and RBAC in Go, TF-IDF + Naive Bayes in Python for category suggestions, Docker Compose for a full local observatory (Prometheus, Grafana, Jaeger), and Kubernetes manifests when you want the same services on a cluster.

## Quick Start

The shortest path is Docker Compose. You need Docker and a `.env` next to the compose file.

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
docker compose up --build -d
```

Then open **[http://localhost:8081](http://localhost:8081)** — that is the React console. Compose also starts the Go API (`8080`), PostgreSQL (`5433`), Mailpit (`8025`), Prometheus (`9090`), Grafana (`3000`), and Jaeger (`16686`). Goose migrations run as a one-shot service before the API comes up. The ML process stays on the compose network (no host port); the API talks to it internally. SMTP stays internal (`mailpit:1025`); only the Mailpit UI is published. After a claim, force-assign, auto-route, accepted handover, or a comment, the same inbox at **[http://localhost:8025](http://localhost:8025)** shows those notices — not only password-reset mail.

Health checks:

```bash
curl http://localhost:8080/api/healthz
curl http://localhost:8081/
```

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

Start as **`senior@ghost.local` / `senior`**: open the queue (`[demo]` tickets, including unassigned Open), Analytics (live Overview / Capacity / Inbox; 14-day Categories and Volume), a technician account from Capacity, Handovers (pending), and Settings (routing and VIP already populated). Switch to `client@ghost.local` to create a ticket; `junior@ghost.local` to open an unassigned ticket (read-only until claim), then claim and request a handover. Extra clients exist so VIP and owner mix can be tested.

Without `SEED_DEMO` the database is empty after migrate. There is no bootstrap admin: `POST /api/users` requires an existing admin, so you cannot create the first user from the UI.

Kubernetes keeps `SEED_DEMO: "0"`. Users created later in Settings must **Update password** on first login.

## Usage

### Console

After login you get a dark, role-aware UI with a left sidebar. Queue: All / Mine / Inbox / Paused / Breached, poll every 20s (pauses while the tab is hidden; a failed poll keeps the current rows), header **Delete** then Confirm / Select visible / Cancel (checkboxes on the row). Junior+ can open any live ticket. Comment and upload need owner, assignee, or senior+; junior/mid on an unassigned ticket get 403. Ticket detail: comments, attachments, suspend/resume, resolve/approve/close, trash by owner or senior+. People show as email local-part plus a short id (`Mid (b272703c)`, `You` for self). Create has category suggestion and image attachments (same types as the thread). Handovers include **New handover** on `/handovers`. Trash matches the queue: header Delete / Restore, row Restore / Delete forever; bulk is a loop of existing PUTs. Analytics (senior+): **live** Overview, Capacity (active / cap bar; uncapped 999 is `—`), and Inbox (priority split, oldest five); Categories and Volume follow the range chips. Capacity links to a technician account. Settings: SLA, hours, routing, VIP, limits, users. Account is a hub: profile, workload, pages (Tickets, Activity for junior+, Password), and Sign out. Users, Routing, and VIP use the same list-first layout (Create in the header, filters always visible). Login also has **Update password** (first login) and **Forgot password**.

### Platform

| Piece | What it does |
| --- | --- |
| **Category suggest** | `scikit-learn` TF-IDF + Multinomial Naive Bayes on 1227 labeled helpdesk rows — a classifier, not an LLM. Suggests category/subcategory before create; the client can accept or override. Weak scores fall back to `"Other"`. Tests keep a held-out set (phrases absent from `data.csv`) at ≥65% category accuracy. |
| **Auto-routing & VIP** | Category/subcategory rules assign a technician. VIP client→technician mappings win, still subject to workload limits. |
| **SLA** | Deadlines from `sla_settings` counted in business hours (default Mon–Fri 09:00–17:00, `Europe/Warsaw`). Suspend pauses the clock; resume keeps **remaining** business time. |
| **Workload & RBAC** | Five roles (`client`, `junior`, `mid`, `senior`, `admin`) with concurrent-ticket caps (defaults junior 3, mid 5, senior 10, admin 999). Assign/VIP/auto-route/handover accept check the cap in a transaction. |
| **Handovers** | Formal transfer: request → accept/reject, with senior+ admin resolve. |
| **Lifecycle** | `Open` → `Solved` → `Client Approved` → `Closed`. Analytics treats assigned `Open` as in progress. The creator or senior+ can move a ticket to trash (30 days, then purge) or restore it. |
| **Audit** | Immutable `audit_logs` per ticket action. |
| **Auth** | JWT access (1h, memory) + rotating refresh tokens (60d, `sessionStorage`). Reload keeps the session; closing the tab signs you out. Rate-limited login, refresh, revoke, change-password, and forgot-password. `GET /api/password-policy` is public; the SPA checklist uses that JSON. |
| **Ticket mail** | After a successful write (not inside the cap+assign lock): create that auto-assigns (VIP/rule), claim, force-assign, and accepted handover mail the **new assignee**; a comment mails the other party (client ↔ assignee). The actor never gets mail for their own action. SMTP failure is logged; the ticket still saves. No `SMTP_HOST`: the API still starts and sends nothing. Compose: open **[http://localhost:8025](http://localhost:8025)**. There is no mail on suspend, trash, or close. |
| **Attachments** | JPEG/PNG/WEBP, size from `MAX_UPLOAD_SIZE_BYTES`. Default store is the local folder `./uploads`. Set `S3_BUCKET` (plus endpoint/keys) and bytes go to an S3-compatible bucket instead — same UI. Compose default `up` stays on the folder. Optional SeaweedFS: `docker compose --profile seaweed -f docker-compose.yml -f docker-compose.seaweed.yml up --build -d` (S3 at `http://localhost:8333`). |
| **Forgot password** | Same 200 for every email (no enumeration). Tokens are SHA-256, 1h TTL, one unused token per user. The JSON never includes `reset_token`. Locally Compose sends a plaintext mail through Mailpit; open **[http://localhost:8025](http://localhost:8025)** and follow `/reset-password?token=…`. SMTP errors still return that 200 (logged only). Production (`k8s` ConfigMap `ENV: production`) has no Mailpit; without `SMTP_HOST` the API still starts and still never returns the token. |

SLA remaining time on resume, the assign cap transaction, and refresh-token reuse are spelled out in [`docs/design.md`](docs/design.md) — do not “simplify” those paths without reading it.

### Observability

Prometheus, Grafana, and Mailpit are **Compose only**. They are not in [`k8s/`](k8s/). On the cluster you get Jaeger and in-cluster `/metrics` (not on the HTTPRoute).

| Piece | Compose | Kubernetes |
| --- | --- | --- |
| Prometheus | [http://localhost:9090](http://localhost:9090) | — |
| Grafana | [http://localhost:3000](http://localhost:3000) — `admin` / `admin`. Datasource Prometheus is provisioned; home dashboard **RemedyLog** (API HTTP rate/latency, ML `ml_categorize_*`, Go goroutines, process RSS). | — |
| Mailpit | [http://localhost:8025](http://localhost:8025) — reset mail **and** ticket notices (assign, comment, handover accept). SMTP is inside the compose network. | — (no `SMTP_HOST`; forgot-password still 200, no token in JSON; ticket mail is skipped) |
| Jaeger | [http://localhost:16686](http://localhost:16686) | `k8s/jaeger.yaml` |
| `/metrics` | [http://localhost:8080/metrics](http://localhost:8080/metrics) | cluster-internal (not on the HTTPRoute) |
| `/debug/pprof/` | senior+ on the API | cluster-internal, senior+ |

### CI / CD

Pushes and PRs to `main` run [`.github/workflows/ci.yaml`](.github/workflows/ci.yaml): Go tests + fmt/vet/staticcheck/gosec, Python pytest + black/flake8, frontend Vitest + Prettier + ESLint + `tsc`.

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

Do **not** commit `k8s/secrets.yaml` (gitignored). There is no demo seed on the cluster (`SEED_DEMO: "0"`). If the database has no users after migrate, set both bootstrap keys in the secret (password rules are the same as in the API), restart the backend Deployment, log in, and **Update password**. Leave the keys blank to skip. An existing `secrets.yaml` without those keys still starts the pod (`optional: true`).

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

Image tags in the Deployments and migrate Job are the SemVer in [`VERSION`](VERSION) (`0.11.0` now). Bump `VERSION` and these four files together:

- `k8s/backend-deployment.yaml`
- `k8s/ml-deployment.yaml`
- `k8s/frontend-deployment.yaml`
- `k8s/migrate-job.yaml`

Attachments go to in-cluster SeaweedFS (`k8s/seaweed.yaml`, S3 on port 8333) when `S3_BUCKET` is set in `secrets.yaml` (same `S3_*` vars as Compose). Keys in the secret must match the Seaweed ConfigMap identities. Leave PVC `backend-uploads-pvc` in the manifests; unused disk is fine. Do not raise backend replicas while uploads still live on that RWO volume — a second pod will not see (or may not mount) the files. With S3 set, backend HPA is `minReplicas: 2` / `maxReplicas: 3` and PDB `minAvailable: 1` (RollingUpdate already uses `maxUnavailable: 0`). External S3 is the same secret with a different `S3_ENDPOINT` (and NetworkPolicy egress to that endpoint, not `app: seaweed`).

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

CronJob `db-backup` (02:00 UTC) writes the same dump onto PVC `db-backup-pvc` and keeps the last seven files. That volume is still in the cluster — copy a dump off it if the node dies. Run one now, then pull the file while the job pod is around:

```bash
kubectl create job -n remedylog --from=cronjob/db-backup db-backup-now
kubectl wait --for=condition=complete job/db-backup-now -n remedylog --timeout=120s
POD=$(kubectl get pods -n remedylog -l job-name=db-backup-now -o jsonpath='{.items[0].metadata.name}')
FILE=$(kubectl exec -n remedylog "$POD" -- sh -c 'ls -1t /backup/remedylog-*.sql | head -1')
kubectl cp "remedylog/${POD}:${FILE}" ./remedylog.sql
```

## Contributing

### Clone

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
```

### Go backend

```bash
cd backend-core
go test -cover ./...
test -z "$(go fmt ./...)"
go vet ./...
staticcheck ./...
go build -o api ./cmd/api
```

`DB_URL` in `.env` should point at Postgres on `localhost:5433` if you are running the database from Compose and the API on the host.

### Python ML service

```bash
cd service-ml
pip install -r requirements.txt
pip install -r requirements-dev.txt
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

`npm run dev` serves Vite at [http://localhost:5173](http://localhost:5173). Compose frontend stays on [http://localhost:8081](http://localhost:8081). Vite expects the API at the URL in `VITE_API_URL` (Compose builds the image with `http://localhost:8080`).

### Pull requests

Fork the repository and open a pull request against `main`. CI must stay green (Go, Python, and frontend jobs).

## License

MIT. See [LICENSE](LICENSE).
