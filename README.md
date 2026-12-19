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

You need Git, Docker, and the Docker Compose plugin.

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
docker compose up --build -d
```

Open **[http://localhost:8081](http://localhost:8081)** for the console. Goose migrations run as a one-shot service before the API starts. Every published port binds to `127.0.0.1`.

| Service | Address |
| --- | --- |
| React console | [http://localhost:8081](http://localhost:8081) |
| Go API | [http://localhost:8080](http://localhost:8080) |
| Mailpit | [http://localhost:8025](http://localhost:8025) |
| Grafana | [http://localhost:3000](http://localhost:3000) |
| Prometheus | [http://localhost:9090](http://localhost:9090) |
| Jaeger | [http://localhost:16686](http://localhost:16686) (OTLP `4317` gRPC, `4318` HTTP) |
| PostgreSQL | `localhost:5433` |

The ML service and SMTP stay on the Compose network. Health checks:

```bash
curl http://localhost:8080/api/healthz   # pings Postgres, 503 when it is down
curl http://localhost:8080/api/livez     # process only
```

### Demo accounts

Compose sets `SEED_DEMO=1`, which loads seven `*@ghost.local` accounts, 44 `[demo]` tickets stamped across about 14 days, three pending handovers, four routing rules, and two VIP mappings. The password is the local part of the email:

| Login | Password | Role |
| --- | --- | --- |
| `admin@ghost.local` | `admin` | admin |
| `senior@ghost.local` | `senior` | senior |
| `mid@ghost.local` | `mid` | mid |
| `junior@ghost.local` | `junior` | junior |
| `client@ghost.local` | `client` | client |
| `client2@ghost.local` | `client2` | client |
| `client3@ghost.local` | `client3` | client |

Start as **`senior@ghost.local` / `senior`**. The [demo walkthrough](docs/usage.md#demo-walkthrough) goes through the client, technician, senior, and admin views; first-admin bootstrap without the seed is in [Local lab](docs/usage.md#local-lab-seed_demo).

### Screenshots

Taken from the seeded Compose demo at 1440 px wide.

![Ticket queue signed in as senior, listing seeded demo tickets with the All, Mine, Inbox, Paused, and Breached filters](docs/images/screenshot-queue.png)

The queue as `senior@ghost.local`.

![Ticket detail with SLA chips above the comment thread](docs/images/screenshot-ticket.png)

A ticket with its SLA chips and comment thread.

![Analytics page for a senior with the Overview, Capacity, Inbox, and Categories sections](docs/images/screenshot-analytics.png)

Analytics as senior: Overview, Capacity, Inbox, and 14-day Categories.

## Features

- **Category suggestion.** TF-IDF + Multinomial Naive Bayes trained on 1227 labeled helpdesk rows suggests a category before create; the client can override it.
- **Auto-routing and VIP.** Category rules and VIP client→technician mappings assign a technician, within workload limits.
- **Business-hours SLA.** Deadlines count business hours; suspend pauses the clock and resume keeps the remaining business time.
- **Workload caps and RBAC.** Five roles (`client`, `junior`, `mid`, `senior`, `admin`); every assignment path checks the cap under a row lock in one transaction.
- **Handovers, lifecycle, trash, audit.** Formal transfer with accept/reject, `Open` → `Solved` → `Client Approved` → `Closed`, 30-day trash, append-only audit log.
- **Auth.** Short-lived JWT access tokens and rotating refresh tokens stored as SHA-256; refresh reuse revokes every session. Per-IP and per-email rate limits.
- **Mail and attachments.** Ticket notices and password reset over optional SMTP; image attachments on local disk or S3 (SeaweedFS).
- **Operations.** Prometheus metrics, a provisioned Grafana dashboard, OpenTelemetry traces in Jaeger, Kustomize manifests with NetworkPolicies, a migration Job, and a Postgres backup CronJob.

The exact behavior of each piece is in [`docs/usage.md`](docs/usage.md#platform); the three invariants (SLA on resume, cap + assign, refresh reuse) are in [`docs/design.md`](docs/design.md).

## Documentation

| Document | Contents |
| --- | --- |
| [`docs/usage.md`](docs/usage.md) | Demo lab and walkthrough, console, platform rules, configuration (production mode, logs, attachments, SMTP), observability |
| [`docs/kubernetes.md`](docs/kubernetes.md) | Manifests, kind and real clusters, secrets, migrations and upgrades, hardening, Postgres backup and restore |
| [`docs/ci-cd.md`](docs/ci-cd.md) | CI jobs, scanners, Dependabot, image publishing, branch protection |
| [`docs/development.md`](docs/development.md) | Toolchain versions, check scripts, running each service locally, repository layout, pull requests |
| [`docs/architecture.md`](docs/architecture.md) | Components, data model, flows, decisions, known gaps, claims and the tests that hold them |
| [`docs/design.md`](docs/design.md) | The three invariants |
| [`CHANGELOG.md`](CHANGELOG.md) | Release history; the current version is in [`VERSION`](VERSION) and is also the image tag |

## Scope and known limitations

- ML is a small English-language text classifier, not an LLM. It only suggests a category. The held-out accuracy floor (≥65%) is a test criterion, not a measured production accuracy.
- Compose is the reproducible local demo; its credentials are lab defaults. `ENV=production` requires a JWT secret of at least 32 bytes, an explicit CORS origin, and `S3_BUCKET`, and ignores the demo seed.
- SMTP is optional and best-effort. Without it, password recovery returns the same 200 and sends nothing.
- Prometheus, Grafana, and Mailpit are Compose only. CD publishes images to Docker Hub and does not deploy to a cluster.
- CI validates the Kubernetes manifests against their schemas but does not apply them.
- Known gaps that matter most to an operator (full list in [`docs/architecture.md`](docs/architecture.md#12-known-gaps)):
  - `/metrics` has no authentication; keep the API port private.
  - Auth rate limits are counted per API process, so each replica adds its own budget and a restart empties it.
  - The SQL backup does not include attachments; nothing backs up the SeaweedFS volume.
  - On kind the Gateway gets no address; the only way in is `kubectl port-forward`.

## Contributing

Open a pull request against `main`; all 16 CI checks must pass. Run `scripts/ci-all` and `scripts/ci-scan --images` (scanners and image scans; needs Docker) to reproduce them locally. See [`docs/development.md`](docs/development.md).

## License

MIT. See [LICENSE](LICENSE).
