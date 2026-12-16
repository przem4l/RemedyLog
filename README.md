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
| **Attachments** | JPEG/PNG/WEBP only, detected from the file bytes; a name with another extension (`.exe`, `.svg`, `.html`, …) is refused (415). One file per request, at most 20 per ticket (409). The size limit is the global setting `MAX_UPLOAD_SIZE_BYTES` (default 5242880, i.e. 5 MiB, from migration `009`; senior+ change it in Settings within 1 to 10485760, i.e. 10 MiB); a larger file is 413. It is a database row, not an environment variable. Default store is the local folder `./uploads`. Set `S3_BUCKET` (plus endpoint/keys) and bytes go to an S3-compatible bucket instead — same UI. With `ENV=production` the API refuses to start when `S3_BUCKET` is empty; other environments, Compose included, may use the folder. Compose default `up` stays on the folder, mounted from the named volume `uploads_data` at `/app/uploads`, so rebuilding or recreating the API keeps attachments and `docker compose down -v` deletes them. Optional SeaweedFS: `docker compose --profile seaweed -f docker-compose.yml -f docker-compose.seaweed.yml up --build -d` (S3 at `http://localhost:8333`). Stop it with `docker compose --profile seaweed down`; a plain `down` skips profile services, so `remedylog-seaweed` keeps running and the network cannot be removed. The container name is fixed, so a later `--profile seaweed up` from another Compose project or checkout fails with a name conflict (the same project reuses the container). |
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
| Jaeger | [http://localhost:16686](http://localhost:16686) | `k8s/base/jaeger.yaml` (in memory, at most 20000 traces) |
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

Pushes and PRs to `main` run [`.github/workflows/ci.yaml`](.github/workflows/ci.yaml). A new push to a PR cancels the run it replaces; runs on `main` are never cancelled.

| Job | What it checks |
| --- | --- |
| `versions` | `scripts/check-versions` |
| `backend-tests` | `go test -cover`, gosec |
| `backend-style` | gofmt, `go vet`, staticcheck |
| `backend-generated` | `scripts/ci-gen`: regenerated sqlc code and mocks must match the commit |
| `backend-vulns` | govulncheck on `backend-core` |
| `ml-tests` | pytest |
| `ml-style` | black, flake8 |
| `ml-audit` | pip-audit on `requirements.txt` and `requirements-dev.txt` |
| `frontend-tests` | Vitest |
| `frontend-style` | Prettier, ESLint, `tsc --noEmit` |
| `frontend-audit` | `npm audit` on `package-lock.json`, dev dependencies included; fails at high or critical |
| `secrets` | gitleaks over the full Git history |
| `config-lint` | hadolint on the three Dockerfiles (`.hadolint.yaml`), actionlint on the workflows, kubeconform on the rendered `k8s/base` and `k8s/overlays/local` plus `k8s/secrets.example.yaml` |
| `images` | Matrix over backend, ml, frontend. Builds the image with the CD build args (never pushed) and runs trivy; fails on HIGH or CRITICAL vulnerabilities that have a fixed version |

The setup steps read the Go, Node, and Python versions from `backend-core/go.mod`, `frontend/.nvmrc`, and `service-ml/.python-version`. Every action is pinned by commit SHA, with the release in a trailing comment. The workflow token is read-only (`contents: read`), and checkouts do not keep credentials.

Each scan job (`backend-vulns`, `ml-audit`, `frontend-audit`, `secrets`, `config-lint`, `images`) calls `scripts/ci-scan <check>`. That script holds the only copy of the scanner pins (images by digest, govulncheck and pip-audit by version), so a local run gives the CI result. `scripts/ci-scan` runs every check but the image scans, `scripts/ci-scan --images` adds them, and `scripts/ci-scan <check>` runs one. It needs Docker and, for most checks, the network, so `scripts/ci-all` does not call it.

[`.gitleaksignore`](.gitleaksignore) lists fingerprints (commit, file, rule, line) of known findings in the Git history, each with its reason. A fingerprint matches one commit only, so the same secret committed again still fails the `secrets` job. An ignored finding is still in the history; ignoring it here does not make the value safe to keep using.

[`.github/dependabot.yml`](.github/dependabot.yml) runs monthly with four update entries in two ecosystems: Docker base images in three directories, `backend-core`, `service-ml`, and `frontend` (one grouped PR per directory), and GitHub Actions (SHA and comment updated together). Go modules and npm and pip packages have no Dependabot entry; the audit jobs report their known vulnerabilities. Base images are pinned as tag@digest, and the runtime versions have one source each (`toolchain` line in `go.mod`, `.nvmrc`, `.python-version`), which `scripts/check-versions` enforces. Dependabot therefore ignores the updates that change a runtime line: Go and Python minor and major, Node major, and nginx minor and major (odd nginx minors are mainline; the repo tracks stable). Digest and patch updates still come, as do Node and Alpine minor updates. A Go, Node, or Python tag bump must change the version file in the same PR, or the `versions` job fails.

[`.github/workflows/cd.yaml`](.github/workflows/cd.yaml) runs after CI completes, and its job runs only when that CI run succeeded and was triggered by a push to `main` of this repository (not a PR, not a fork). One publishing job runs at a time (job-level `concurrency`, so skipped runs never join the queue); a newer one waits, and if a third arrives meanwhile, the waiting one is cancelled and that commit gets no `<git-sha>` image until CD is re-run for it by hand. It calls `scripts/publish-image` for `DOCKER_USERNAME/remedylog-backend`, `DOCKER_USERNAME/remedylog-ml`, and `DOCKER_USERNAME/remedylog-frontend`, with these tags:

- `:<git-sha>`, the full commit SHA, for every commit. The script builds and pushes it when absent. A re-run of CD for the same commit reuses the pushed image and does not rebuild it.
- `:<VERSION>`, created once in the registry from the `<git-sha>` image, with the same digest and no rebuild. If the tag already exists at another digest, the script leaves it, prints a warning, and succeeds, so a commit that does not bump `VERSION` still publishes its `<git-sha>` image.
- No `latest` tag.

A registry lookup that fails for any reason other than "not found" (auth, network, rate limit) fails the run, so a transient error cannot move a version tag. The script cannot stop someone with push rights from overwriting a tag by hand; if your Docker Hub plan offers tag immutability, enabling it on the three repositories closes that gap.

`<VERSION>` is the SemVer in the root [`VERSION`](VERSION) file (currently `1.0.0`). CD stops at the registry; it does not apply `k8s/` or roll the cluster. `k8s/base/kustomization.yaml` sets that same SemVer as the tag of all three images (`images:` `newTag: "1.0.0"`), and `scripts/check-versions` fails when it drifts from `VERSION`. Apply the manifests yourself after a push (see [Kubernetes](#kubernetes)). Required GitHub secrets: `DOCKER_USERNAME`, `DOCKER_PASSWORD`. [`CHANGELOG.md`](CHANGELOG.md) lists what each version contains.

### Kubernetes

Manifests live in [`k8s/`](k8s/) as a Kustomize base plus overlays. You need a cluster with Gateway API (Envoy Gateway) and a CNI that enforces NetworkPolicies.

| Path | Contents |
| --- | --- |
| `k8s/base/` | Every manifest the app needs except the Secret. `kustomization.yaml` is the only place for the app image tag: its `images:` list sets `newTag` for `przem4l/remedylog-backend`, `-ml`, and `-frontend` to the SemVer in [`VERSION`](VERSION); the manifests name the images without a tag. |
| `k8s/overlays/local/` | kind: images `remedylog-backend:local`, `remedylog-ml:local`, `remedylog-frontend:local` with `imagePullPolicy: Never` (backend, ml, frontend, and the `db-migrate` Job), and `CORS_ORIGIN: "http://localhost:8088"`. |
| `k8s/secrets.example.yaml` | Template for Secret `remedylog-secrets`. Copy it to `k8s/secrets.yaml` (gitignored) and apply it on its own before the overlay; Kustomize does not include it. |

`scripts/check-versions` fails when a `newTag` in `k8s/base/kustomization.yaml` differs from `VERSION`, when one of the three images has no entry or more than one, or when a manifest under `k8s/base` writes its own tag or digest for an app image. A release bumps `VERSION` and the three `newTag` values together.

The HTTPRoute sends `/api` to the backend Service and `/` to the frontend. Grafana, Prometheus, and Mailpit are Compose-only — see [Observability](#observability). `/metrics` and `/debug/pprof` stay cluster-internal.

**1. Local cluster (kind)**

Tested on kind v0.33.0 (Kubernetes v1.37.0; kindnet enforces NetworkPolicy) with Envoy Gateway v1.10.1. The build, apply, and port-forward commands are the ones in the header comment of [`k8s/overlays/local/kustomization.yaml`](k8s/overlays/local/kustomization.yaml).

```bash
go install sigs.k8s.io/kind@v0.33.0     # or the release binary
kind create cluster --name remedylog
kubectl apply --server-side -f https://github.com/envoyproxy/gateway/releases/download/v1.10.1/install.yaml
kubectl -n envoy-gateway-system wait --for=condition=Available deployment/envoy-gateway --timeout=5m

docker build -t remedylog-backend:local backend-core
docker build -t remedylog-ml:local service-ml
docker build -t remedylog-frontend:local frontend      # no VITE_API_URL: same origin behind the Gateway
kind load docker-image remedylog-backend:local remedylog-ml:local remedylog-frontend:local --name remedylog

cp k8s/secrets.example.yaml k8s/secrets.yaml   # edit; set BOOTSTRAP_ADMIN_* (no demo seed on the cluster)
kubectl apply -f k8s/base/namespace.yaml
kubectl apply -f k8s/secrets.yaml
kubectl apply -k k8s/overlays/local
kubectl -n remedylog wait --for=condition=complete job/db-migrate --timeout=10m
kubectl -n remedylog rollout status deployment/backend-deployment --timeout=10m

kubectl -n envoy-gateway-system port-forward service/$(kubectl -n envoy-gateway-system get service -l gateway.envoyproxy.io/owning-gateway-namespace=remedylog,gateway.envoyproxy.io/owning-gateway-name=remedylog-gateway -o jsonpath='{.items[0].metadata.name}') 8088:80
```

Then open **[http://localhost:8088](http://localhost:8088)** (the overlay's `CORS_ORIGIN`; no Compose service uses 8088).

- The overlay is applied in one go, `db-migrate` included. Its `wait-for-db` init container runs `pg_isready` until postgres answers, then `goose up` runs. Until the schema exists, a backend pod with `BOOTSTRAP_ADMIN_*` set exits at start (`relation "users" does not exist`) and kubelet restarts it with backoff; without those keys it starts and its API calls fail. Either way it converges once the Job completes, with no manual step (30–68 s on kind).
- Log in with the bootstrap admin. The first login requires a password change (**Update password** in the UI, `POST /api/users/change-password`).
- The Gateway is `Accepted` but not `Programmed` on kind: nothing assigns it a LoadBalancer address, so the way in is the port-forward to the Envoy Service.
- `kubectl port-forward` exits when the server answers 413 to an oversized upload before reading the whole body. Start it again.
- Without metrics-server (kind has none), `kubectl get hpa` shows `<unknown>` targets and the HPAs do not scale.
- After rebuilding an image under the same `:local` tag, load it again and run `kubectl -n remedylog rollout restart deployment/<name>`.

**2. Real cluster**

Write your own overlay with `resources: [../../base]` and patch what differs: `CORS_ORIGIN` (the base value is a placeholder), `TRUSTED_PROXY_CIDRS`, and the registry (`newName` under `images:`) if you do not pull `przem4l/remedylog-*`. Leave the tag to the base `images:`: it is the `VERSION` that CD pushes. Apply in the same order as on kind: `k8s/base/namespace.yaml`, your `secrets.yaml`, then `kubectl apply -k` your overlay. The Gateway gets its address from the cloud LoadBalancer.

The GatewayClass references EnvoyProxy `remedylog-proxy` (`k8s/base/gateway.yaml`), which sets `externalTrafficPolicy: Local` on the Envoy Service that Envoy Gateway generates. Envoy then sees the real client address and puts it in `X-Forwarded-For`. The cost: a node with no Envoy pod drops LoadBalancer and NodePort traffic. Cloud load balancers skip such nodes through the Service's health-check node port; anything that targets a node port directly must pick nodes that run Envoy. `kubectl port-forward` goes to the pod and is not affected.

**3. Secrets and configuration**

Edit `JWT_SECRET`, the Postgres password, `DATABASE_URL`, and the five `S3_*` keys (access and secret key must match the `seaweed-s3-config` ConfigMap in `k8s/base/seaweed.yaml`). Do **not** commit `k8s/secrets.yaml`. There is no demo seed on the cluster (`SEED_DEMO: "0"`).

- **Attachments.** The API keeps no files on the cluster: attachments go to in-cluster SeaweedFS (`k8s/base/seaweed.yaml`, S3 on port 8333) and there is no uploads PVC. All five `S3_*` keys are required; a missing one stops the backend pod at start (`CreateContainerConfigError`). An empty `S3_BUCKET` also stops it, because with `ENV: production` the API exits at startup with `S3_BUCKET must be set in production`. External S3 is the same secret with a different `S3_ENDPOINT` (and NetworkPolicy egress to that endpoint, not `app: seaweed`).
- **Client IP.** `TRUSTED_PROXY_CIDRS` in the ConfigMap (`10.244.0.0/16`, the kind pod network) names the Envoy Gateway pods whose `X-Forwarded-For` the API trusts for the client IP. Set it to the pod CIDR of your cluster, or every client shares one rate-limit bucket. Compose leaves it empty because the API is published directly.
- **Bootstrap admin.** If the database has no users, set both `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` (password rules are the same as in the API), apply the secret, restart the backend Deployment, log in, and **Update password**. Leave the keys blank to skip. The bootstrap and SMTP credential keys are optional references, so a `secrets.yaml` without them still starts the pod.
- **Mail.** Off by default. To send it, set `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, and `SMTP_FROM` in the ConfigMap (`k8s/base/configmap.yaml`, or a patch in your overlay), put relay credentials (if any) in the optional `SMTP_USERNAME` and `SMTP_PASSWORD` secret keys, and enable the commented SMTP example in `backend-egress` (`k8s/base/networkpolicy.yaml`) with the relay's address and port.

**4. Migrations and upgrades**

Goose is a one-shot Job (`db-migrate`), not an initContainer on every backend replica. The Job deletes itself 10 minutes after it finishes; a later apply recreates it and `goose up` runs again (a no-op on a current schema). Job pod templates are immutable, so before applying a new image tag:

```bash
kubectl -n remedylog delete job db-migrate --ignore-not-found
kubectl apply -k k8s/overlays/local     # or your overlay
kubectl -n remedylog wait --for=condition=complete job/db-migrate --timeout=10m
```

The apply also sets the backend and ML Deployments back to their manifest `replicas: 2`, so one the HPA has scaled out drops to 2 pods until the HPA scales it up again (see [`docs/architecture.md`](docs/architecture.md#11-decisions-and-trade-offs)). The Job fails after 10 minutes in all (`activeDeadlineSeconds`), the same as the wait above, so `wait-for-db` does not loop forever on a database that never comes up. The new backend pods roll out while the Job migrates, so a migration must stay compatible with the previous release. Migration `023` is not: it renames `refresh_tokens.token` to `token_hash`, so old API pods break once it runs and new ones break before it. For that upgrade, delete `backend-hpa` and scale the backend Deployment to 0 first, so no old pod runs after the migration; the apply then restores the HPA and replicas, and login and refresh fail on the new pods until the Job completes. Rolling `023` back deletes every refresh token, which signs everyone out.

**5. Workload hardening**

Every pod runs with `automountServiceAccountToken: false`, seccomp `RuntimeDefault`, a non-root user (SeaweedFS included), `allowPrivilegeEscalation: false`, all capabilities dropped, and a read-only root filesystem; writable paths are `emptyDir` volumes with a `sizeLimit` or the data claims (table in [`docs/architecture.md`](docs/architecture.md#32-kubernetes)). Backend, ML, and frontend sleep 5 s in `preStop`, so Envoy and kube-proxy drop the pod from their endpoints before it stops accepting connections. nginx writes its error log to stderr, so `kubectl logs` shows it. Jaeger keeps at most 20000 traces in memory (`MEMORY_MAX_TRACES`). SeaweedFS uses strategy `Recreate`, because its filer takes a file lock on the claim and a second pod fails at start.

**6. Postgres backup**

Users, tickets, SLA, and VIP live on the `db` StatefulSet (`db-0`, PVC `db-data-db-0`). `k8s/secrets.yaml` is JWT, Postgres login, S3 keys, and optional bootstrap — it is **not** a data backup. Copying that file does not restore a deleted namespace. The SQL dump does not include attachments: they are in SeaweedFS (PVC `seaweed-data-pvc`), which nothing here backs up.

Take a copy straight from the running database pod (plain SQL on stdout; local socket, so no password on the command):

```bash
kubectl -n remedylog exec db-0 -- sh -c \
  'pg_dump -U "$POSTGRES_USER" -d remedylog --no-owner --clean --if-exists' \
  > remedylog.sql
```

CronJob `db-backup` (`0 2 * * *`; no `timeZone` is set, so 02:00 in the controller's time zone, UTC on most clusters) writes the same dump onto PVC `db-backup-pvc` and keeps the last seven files. `pg_dump` writes to a `.tmp` file that gets its `remedylog-*.sql` name only after it succeeds, so a failed run leaves no file and evicts no older dump. A finished Job is deleted after 24 hours. That volume is still in the cluster — copy a dump off it if the node dies. The Job pod exits when the dump is written, and `kubectl cp` cannot read from a completed pod, so mount the claim read-only in a short-lived reader pod and copy from that:

```bash
# optional: a fresh dump now
kubectl -n remedylog delete job db-backup-now --ignore-not-found
kubectl -n remedylog create job --from=cronjob/db-backup db-backup-now
kubectl -n remedylog wait --for=condition=complete job/db-backup-now --timeout=120s

kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Pod
metadata:
  name: backup-reader
  namespace: remedylog
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    runAsUser: 999
    runAsGroup: 999
    seccompProfile:
      type: RuntimeDefault
  containers:
    - name: reader
      image: postgres:15.18
      command: ["sleep", "3600"]
      securityContext:
        allowPrivilegeEscalation: false
        readOnlyRootFilesystem: true
        capabilities:
          drop: ["ALL"]
      volumeMounts:
        - name: backup
          mountPath: /backup
          readOnly: true
  volumes:
    - name: backup
      persistentVolumeClaim:
        claimName: db-backup-pvc
        readOnly: true
EOF
kubectl -n remedylog wait --for=condition=Ready pod/backup-reader --timeout=120s
FILE=$(kubectl -n remedylog exec backup-reader -- sh -c 'ls -1t /backup/remedylog-*.sql | head -1')
kubectl cp "remedylog/backup-reader:${FILE}" ./remedylog.sql
kubectl -n remedylog delete pod backup-reader
kubectl -n remedylog delete job db-backup-now --ignore-not-found

test -s remedylog.sql && tail -n 8 remedylog.sql | grep -x -- '-- PostgreSQL database dump complete'
```

Restore only a file for which that last command prints `-- PostgreSQL database dump complete`: an empty or cut-off file does not have it. (`pg_dump` 15.14 and later ends the file with a `\unrestrict` line after the marker, so the marker is not on the last lines.)

Keep `remedylog.sql` off the cluster. To load it back onto the same StatefulSet, stop the API first (the HPA would otherwise bring the pods back). In the kind drills the API was down for 14–16 s:

```bash
kubectl -n remedylog delete hpa backend-hpa --ignore-not-found
kubectl -n remedylog scale deployment/backend-deployment --replicas=0
kubectl -n remedylog wait --for=delete pod -l app=backend --timeout=120s
kubectl -n remedylog exec -i db-0 -- sh -c 'psql -U "$POSTGRES_USER" -d remedylog -v ON_ERROR_STOP=1 --single-transaction' < remedylog.sql
kubectl apply -k k8s/overlays/local     # or your overlay; restores the HPA and replicas
kubectl -n remedylog rollout status deployment/backend-deployment --timeout=5m
```

- Do not apply the overlay between scaling to 0 and `psql`: it resets the replicas and recreates the HPA.
- Restoring over an existing schema works because the dump is made with `--clean --if-exists`. With `--single-transaction` and `ON_ERROR_STOP`, a failed statement leaves the database as it was.
- The apply also recreates `db-migrate` if its TTL has removed it. It starts after `psql` has finished, so `goose up` finds the restored schema and logs `no migrations to run`.
- This lab uses `pg_dump` / `psql`, not a PVC snapshot.

Total loss of the database volume. Stop the API the same way, then re-create only the database from its base manifest (it carries its namespace, and `k8s/overlays/local` does not patch the StatefulSet). Applying the whole overlay here would also start the backend and, if its TTL has removed it, `db-migrate`, whose `goose up` would race `psql` on the empty database. In the kind drill (a 28 KB dump, `db-migrate` already removed by its TTL) the procedure took 25 s, the API down for about 20 s of it:

```bash
kubectl -n remedylog delete hpa backend-hpa --ignore-not-found
kubectl -n remedylog scale deployment/backend-deployment --replicas=0
kubectl -n remedylog wait --for=delete pod -l app=backend --timeout=120s
kubectl -n remedylog delete statefulset db --ignore-not-found
kubectl -n remedylog delete pvc db-data-db-0 --ignore-not-found
kubectl apply -f k8s/base/db-statefulset.yaml
kubectl -n remedylog rollout status statefulset/db --timeout=5m
kubectl -n remedylog exec -i db-0 -- sh -c 'psql -U "$POSTGRES_USER" -d remedylog -v ON_ERROR_STOP=1 --single-transaction' < remedylog.sql
kubectl apply -k k8s/overlays/local     # or your overlay; restores the HPA and replicas
kubectl -n remedylog rollout status deployment/backend-deployment --timeout=5m
```

- On a new volume the postgres image first runs `initdb` and a temporary server that listens only on the unix socket. The probes run `pg_isready -h 127.0.0.1`, so `db-0` becomes Ready, and `rollout status` returns, only once the real server listens on TCP.
- The `kubectl apply -f` above takes the base StatefulSet. If your overlay patches `StatefulSet/db` (storage class, volume size), apply the patched manifest from your overlay instead: `volumeClaimTemplates` cannot be changed on an existing StatefulSet, so a later `apply -k` would fail on a StatefulSet created from the base, and the new claim would get the base size and class.
- The `kubectl apply -k` at the end recreates `db-migrate` when its TTL has removed it; `goose up` then runs on the restored schema and logs `no migrations to run`.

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
| `k8s/` | Kustomize base (`k8s/base/`: deployment, storage, networking, migration, and backup manifests), the kind overlay (`k8s/overlays/local/`), and the Secret template |
| `scripts/` | Local check scripts that mirror CI (`check-versions`, `ci-go`, `ci-ml`, `ci-web`, `ci-gen`, `ci-all`, `ci-scan`) and `publish-image`, which CD uses to push images |
| `docs/` | [`architecture.md`](docs/architecture.md) (components, deployment, flows, trade-offs) and [`design.md`](docs/design.md) (invariants) |
| `CHANGELOG.md`, `VERSION` | Release history and the current SemVer, which is also the published image tag |

## Scope and known limitations

- ML is a small English-language text classifier (TF-IDF with English stop words + Multinomial Naive Bayes), not an LLM. It only suggests a category; the client can override it. The held-out accuracy floor is a test criterion, not a measured production accuracy claim.
- Compose is the reproducible local demo. Its sample credentials and configuration are for local development. Production mode (`ENV=production`) requires a JWT secret of at least 32 bytes, an explicit CORS origin, and a non-empty `S3_BUCKET`, and ignores the demo seed. Compose does not run in production mode and needs no S3.
- SMTP is optional and best-effort. Without `SMTP_HOST`, password recovery still returns the same response but delivers no mail. With `SMTP_HOST` set, `SMTP_FROM` is required and `SMTP_PORT` (1-65535) defaults to `1025` whatever `SMTP_TLS` is (set `587` or `465` yourself). `SMTP_TLS` is `starttls` (STARTTLS required; the send fails if the server does not offer it), `tls` (implicit TLS), `none` (never TLS), or empty (STARTTLS when the server offers it, else plain text; what Mailpit gets). `SMTP_USERNAME` and `SMTP_PASSWORD` enable AUTH PLAIN; set both or neither. Credentials are never sent unencrypted to a host other than `localhost`, `127.0.0.1`, or `::1`. The server certificate is always verified against `SMTP_HOST` (TLS 1.2 or later). An unknown `SMTP_TLS`, an invalid `SMTP_PORT`, a missing `SMTP_FROM`, only one of the two credentials, or `SMTP_TLS=none` with credentials for a remote host stops the API at startup. Each send is bounded by the caller's context, or 30 s when that context has no deadline. An AUTH failure is logged with the server's reply code only. Locally the server is Mailpit.
- Prometheus, Grafana, and Mailpit are included in Compose only. Kubernetes deployment and registry publication are separate operations; CD does not deploy to a cluster.
- Multiple backend replicas need shared attachment storage such as S3/SeaweedFS; the local upload directory (the Compose default) serves one API instance. The Kubernetes manifests require S3 and give the API no volume for attachments.
- CI renders the Kubernetes manifests and validates them against the Kubernetes schemas (kubeconform) but does not apply them, so their settings (`ENV: production`, `SEED_DEMO: "0"`, NetworkPolicies, `/metrics` kept off the HTTPRoute) are checked only by reading them. The Go tests pin what the API does with those values.
- Known gaps that matter most to an operator (full list in [`docs/architecture.md`](docs/architecture.md#12-known-gaps)):
  - `/metrics` has no authentication; keep the API port private.
  - Auth rate limits are counted per API process, so each replica adds its own budget and a restart empties it.
  - The SQL backup does not include attachments; nothing backs up the SeaweedFS volume.
  - On kind the Gateway gets no address; the only way in is `kubectl port-forward`.
- Behaviour claims and the tests that hold them are listed in [`docs/architecture.md`](docs/architecture.md#13-claims-and-the-tests-that-hold-them).

## Development and checks

Local checks use the versions CI reads: Go 1.27.5 (`toolchain` line in `backend-core/go.mod`), Node.js 26.15.0 (`frontend/.nvmrc`), and Python 3.14.11 (`service-ml/.python-version`). With the default `GOTOOLCHAIN=auto`, an older local `go` downloads Go 1.27.5 on first use; `scripts/ci-go` prints the Go it runs with. `scripts/ci-web` and `scripts/ci-ml` warn when the local Node major or Python minor version differs. Go tests that use PostgreSQL (database integration tests and API tests that run the real router) start it through Testcontainers, one container per test package, and require a running Docker daemon.

### Clone

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
```

### Tools

Install these versions into `$(go env GOPATH)/bin`. CI installs the same four (sqlc and mockgen in the `backend-generated` job). Run `go install` inside `backend-core` so the `toolchain` line in `go.mod` selects the Go that builds the tools; a staticcheck built by an older local Go cannot read the export data of the newer toolchain.

```bash
cd backend-core
go install honnef.co/go/tools/cmd/staticcheck@2026.2.2
go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
go install go.uber.org/mock/mockgen@v0.6.0
cd ..
```

`sqlc` reads `backend-core/sqlc.yaml` and writes `backend-core/internal/database`. `mockgen` runs from the `//go:generate` lines in `internal/database/generate.go` and `internal/mlclient/client.go` and writes the test-only packages `internal/database/dbmock` and `internal/mlclient/mlmock`. Their versions match the headers of the generated files and `go.uber.org/mock` in `go.mod`.

`scripts/ci-go` fails when the installed staticcheck or gosec is not exactly the version above; `scripts/ci-gen` does the same for sqlc and mockgen.

### Check scripts

`scripts/` holds check-only scripts that mirror the jobs in [`.github/workflows/ci.yaml`](.github/workflows/ci.yaml). They do not run formatters in write mode and do not install packages into the project (`ci-scan` keeps its pip-audit venv in its own cache). Run them from any directory:

| Script | What it runs |
| --- | --- |
| `scripts/check-versions` | Fails when a Dockerfile base-image tag differs from the `go.mod` `toolchain` line, `.nvmrc`, or `.python-version`; when a `setup-go`, `setup-node`, or `setup-python` step in `ci.yaml` does not read exactly those files; when the staticcheck or gosec version in `ci.yaml` differs from the pin in `scripts/ci-go`, or the sqlc or mockgen version from the pin in `scripts/ci-gen`; or when a `newTag` in `k8s/base/kustomization.yaml` differs from `VERSION`. |
| `scripts/ci-go` | gofmt check, `go vet`, staticcheck, gosec, `go test -cover`, and a build of `./cmd/api`. Needs Docker for Testcontainers. |
| `scripts/ci-ml` | `black --check`, flake8, and pytest, inside an active virtualenv or `service-ml/.venv`. |
| `scripts/ci-web` | `npm run format:check` (Prettier), `npm run lint` (ESLint), `npm run typecheck` (`tsc --noEmit`), `npm test` (Vitest), and `npm run build`. Needs `frontend/node_modules` from `npm ci`. |
| `scripts/ci-gen` | Regenerates sqlc code and mocks in place, then fails if `backend-core/internal/database` or `backend-core/internal/mlclient` differs from the Git index or has untracked files. CI job `backend-generated`. |
| `scripts/ci-all` | `check-versions`, `ci-gen`, `ci-go`, `ci-ml`, and `ci-web` in that order. |
| `scripts/ci-scan` | The scan jobs of CI (see [CI / CD](#ci--cd)): gitleaks, hadolint, actionlint, kubeconform, govulncheck, `npm audit`, pip-audit; `--images` adds the trivy image scans. Needs Docker and the network; not part of `ci-all`. Installs pip-audit into a venv and caches the trivy database under `~/.cache/remedylog-ci`. |

The build steps in `ci-go` and `ci-web` have no CI step of their own; the `images` job builds the API and the SPA inside their Dockerfiles.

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
