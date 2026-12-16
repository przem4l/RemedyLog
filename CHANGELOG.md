# Changelog

This file lists notable changes per version. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Each version is the SemVer in [`VERSION`](VERSION) and the tag CD gives the three published images.

## 1.0.0 - 2026-12-16

1.0.0 is feature-complete for the local Docker Compose lab and the kind cluster. Azure deployment is not part of it. This release adds no database migration.

### Fixed

- Changing an SLA policy no longer rewrites the deadline of a ticket that was claimed or resolved while the recalculation ran.
- The SPA signs the user out when the API rejects a refresh with 401 in the middle of a session, not only at startup.
- The ML service skips the OTLP exporter when `OTEL_SDK_DISABLED=true`, so its tests no longer export spans. Compose and Kubernetes leave the variable unset and export as before.

### Changed

- Go tests share one Postgres container per package; each test gets its own database copied from a migrated template.
- Generated Go mocks live in the test-only packages `internal/database/dbmock` and `internal/mlclient/mlmock`. The obsolete API end-to-end test is removed.
- New regression tests cover SQL guards, list filters, SLA pause in business time, handover and trash races, and SPA session and route guards.

## 0.11.1 - 2026-12-16

### Added

- `docs/architecture.md` with diagrams, an endpoint access matrix, input and session rules, known gaps, and a table that maps documented claims to the tests that hold them.
- `GET /api/password-policy`. The SPA password checklist reads it instead of keeping its own copy of the rules.
- `/api/livez`, a liveness probe that does not touch the database.
- Kustomize layout for Kubernetes: `k8s/base` plus the kind overlay `k8s/overlays/local`.
- CI scans (govulncheck, pip-audit, npm audit, gitleaks, hadolint, actionlint, kubeconform, trivy), `scripts/ci-*` to run the same checks locally, and Dependabot for base images and GitHub Actions.
- Brand wordmark, favicon, README banner, and screenshots.

### Changed

- Reloading the page keeps the session. Transient errors no longer drop it, and throttled refreshes are retried.
- Lifecycle, trash, and handover endpoints answer 404, then 403, then 409. A ticket or handover the caller may not see returns the same 404 as a missing one.
- Claim, force-assign, handover accept, restore, and auto-route check role and cap on the locked user row, and only junior+ can be assignees. A cap refusal is 409 on claim, force-assign, and handover; auto-route then tries the next candidate or leaves the ticket unassigned, and restore brings the ticket back unassigned.
- Kubernetes stores attachments only in S3 (in-cluster SeaweedFS) and has no uploads volume. With `ENV=production` the API refuses to start without `S3_BUCKET`.
- Compose pins its images, runs services with reduced privileges, and binds published ports to `127.0.0.1` unless `HOST_BIND_ADDR` says otherwise.
- CD runs only after a successful CI run on a push to `main`. It publishes one image per commit SHA, creates the version tag once from it, and no longer publishes `latest`.
- With `ENV=production` the API logs JSON. SMTP supports authentication and explicit TLS modes (`SMTP_TLS`).
- Accessibility: form errors and status messages are announced, focus moves into and back out of panels and dialogs, and dropdowns work from the keyboard.

### Fixed

- Business-day stepping no longer loops forever on a 25-hour DST day, and a pause never moves a deadline earlier.
- Resume, unassign, force-assign, and handover transfer compare `sla_deadline` and `suspended_at`, so a concurrent suspend and resume gives 409 instead of a stale deadline.
- First-admin bootstrap is serialized across replicas, so replicas that start together create one admin.
- Analytics buckets match Postgres across DST changes, and the active-ticket metric is accurate.
- Resolved tickets show no SLA label and are left out of the Breached filter. Clients no longer see resolve and handover actions.
- Compose keeps local attachments in a named volume, and Grafana shows idle rates as 0 while targets are up.

### Security

- Refresh tokens are stored as SHA-256 hashes. Migration `023` hashes existing rows and needs the upgrade order in the README on Kubernetes.
- Access tokens must be HS256 with `exp` and `iss` and carry the user's token version. A password change or refresh-token reuse ends every session of that user.
- Auth routes are rate-limited per route class and per account. `X-Forwarded-For` is read only from `TRUSTED_PROXY_CIDRS`.
- Input validation counts text limits in characters, refuses control characters and trailing JSON, lowercases emails, and rejects new passwords over 72 bytes with 400.
- Uploads accept one JPEG, PNG, or WEBP per request, detected by content, at most 20 per ticket; an oversized file is 413. Downloads send `nosniff` and serve only allowed images inline.
- The API and nginx send security headers, and the SPA gets a Content Security Policy built from `VITE_API_URL`. The reset token no longer stays in the address bar.
- The Grafana admin password comes from `GRAFANA_ADMIN_PASSWORD`. Workflow actions are pinned by SHA. The ML image upgrades vulnerable shadow-utils packages and the frontend image upgrades vulnerable busybox packages.

## 0.11.0 - 2026-10-20

### Added

- Analytics shows live Capacity (load and breached count per technician) and Inbox cards, and volume bars. Overview stays live; Categories and Volume follow the date range.

### Changed

- People are labeled by the local part of their email. An uncapped limit (999) shows as a dash.
- Bulk delete moved into the page header. Account settings, Routing, and VIP use the dark layout.
- The demo seed adds dated tickets, extra clients, routing rules, VIP mappings, and pending handovers.

## 0.10.0 - 2026-10-19

### Added

- Bulk actions for selected rows: trash on the queue, and restore or delete forever on the trash list. Each row is a separate call, so one refusal does not undo the others.

### Changed

- A left sidebar replaces the dock.
- Auth screens, queue, trash, ticket detail, new ticket, settings, analytics, handovers, and account use the dark palette.

## 0.9.0 - 2026-10-11

### Added

- The queue polls while the page is open. It keeps the current filter, and a failed poll keeps the rows.
- Kubernetes stores attachments in in-cluster SeaweedFS or external S3, so the API can run more than one replica.
- A Kubernetes CronJob dumps Postgres on a schedule, and the README documents the restore.

### Changed

- The ML training corpus is larger, and tests score held-out tickets.

### Security

- Local attachment files are opened through `os.Root`, so a path cannot leave the upload folder.

## 0.8.0 - 2026-10-09

### Added

- Optional S3-compatible attachment store, used when `S3_BUCKET` is set. The Compose profile `seaweed` runs SeaweedFS for it. The local folder stays the default.

## 0.7.0 - 2026-10-08

### Added

- Ticket mail: the new assignee and the other party of a comment get a notice. A send failure is logged and the write still succeeds. Nobody gets mail for their own action.
- First-admin bootstrap from `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` when the users table is empty.

### Fixed

- A duplicate frontend NetworkPolicy is removed from the Kubernetes manifests.

## 0.6.0 - 2026-10-06

### Added

- Breached filter: the API filters tickets by SLA breach, and the queue has a Breached chip kept in the URL.
- The new ticket form shows the confidence of the ML category suggestion.
- Settings > Users and a technician's account link to that person's tickets.
- Compose provisions the Grafana datasource and dashboards.
- `docs/design.md` describes SLA remaining time, the cap and assign transaction, and refresh-token reuse.

## 0.5.1 - 2026-09-29

### Added

- Forgot and reset password. The reset link goes out by mail (Mailpit in Compose), and the API never returns `reset_token`.
- Demo seed for local Compose with `@ghost.local` accounts and tickets.
- Images can be attached on the new ticket form; they upload after create.
- Trash page actions: restore, delete forever, search, filters, and sort by purge date.
- A handover can be requested from the Handovers page.

### Changed

- Kubernetes image tags are pinned to `VERSION`.

## 0.5.0 - 2026-09-21

### Added

- Analytics charts: created vs resolved volume, per-technician charts, subcategories, and a date range.

## 0.4.2 - 2026-09-20

### Added

- Account page with password change, My tickets, and a Recent list.

## 0.4.1 - 2026-09-18

### Added

- Queue search, filters, sort, and facets. The filter state is kept in the URL, so a filtered view can be shared.

## 0.4.0 - 2026-09-18

### Added

- Settings > Users lists accounts with filters by role, email, and ID. Admins can change account roles.
- The Settings hub shows summaries, and routing rules can be deleted.

## 0.3.1 - 2026-09-15

### Added

- Trash: a deleted ticket stays 30 days and can be restored, then it is purged.

## 0.3.0 - 2026-09-15

### Added

- React console with a role-aware shell, the ticket queue with metrics and filter chips, a new ticket form with ML category suggestion, queue claim, ticket detail with lifecycle actions, force-assign, comments, attachments, and audit, handovers (request, inbox accept, reject, cancel, and reassign), profile KPIs, analytics, and settings (SLA, business hours, role limits, routing, VIP, users).
- Frontend nginx image, Compose service, CI jobs, CD image, and Kubernetes Deployment, route, and NetworkPolicy.

## 0.2.0 - 2026-09-08

### Added

- Login page with session refresh.
- API reads for a ticket by ID, the user list, and settings, with snake_case JSON.

### Changed

- Kubernetes runs goose migrations in a Job instead of an initContainer, Compose runs them in a `migrate` service before the API starts, and containers run as non-root.

### Fixed

- Ticket assign is guarded, workload checks are transactional, and a handover transfer keeps the SLA deadline.
- Ticket lifecycle steps are checked, and uploads fail closed.

### Security

- JWT validation and upload checks are stricter, the `api_key` column is dropped, auth errors reveal less, and request IDs propagate across the request.

## 0.1.0 - 2026-08-09

First versioned release. It covers all work since the repository started on 2026-07-03.

### Added

- Go API on Postgres (goose migrations, sqlc) with users, JWT access and refresh tokens, and five roles: client, junior, mid, senior, admin.
- Tickets with SLA deadlines in Mon-Fri business hours, suspension that recalculates the SLA, assignment under per-role workload limits, handovers, a three-step closing workflow, comments, image attachments, and audit history.
- Python FastAPI classifier (scikit-learn) that suggests a category, and auto-routing by category rules and VIP client mappings.
- Analytics endpoints: a team overview for senior+, and per-technician stats for that technician or senior+.
- Prometheus metrics, Grafana, OpenTelemetry traces to Jaeger, and structured logs with secret redaction.
- Docker Compose environment and Kubernetes manifests (Postgres StatefulSet, Deployments, a backend HPA, Gateway API routing).
- GitHub Actions CI, and CD that pushes images tagged with the commit SHA, the SemVer, and `latest`.

### Security

- Ticket reads and assignment no longer allow access to other users' tickets (IDOR fix).
