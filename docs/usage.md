# Usage

How the Compose demo behaves, what the console and the platform do, how the API is configured, and how to read its metrics and traces. Start with the [Quick Start](../README.md#quick-start); deployment is in [`kubernetes.md`](kubernetes.md).

## Local lab (`SEED_DEMO`)

Compose sets `SEED_DEMO=1`. On API startup (and only then, never when `ENV=production`) that loads seven `*@ghost.local` accounts, 44 `[demo]` tickets stamped across about 14 days, three pending handovers, four routing rules, and two VIP mappings. Assigned open tickets stay within the role caps (junior 3, mid 5, senior 10); the seeded junior starts at its cap. Restarting the API inserts any missing demo titles and restamps demo dates so Analytics is filled. The accounts are listed in the [README](../README.md#demo-accounts); the password is the local part of the email.

Start as **`senior@ghost.local` / `senior`**: open the queue (`[demo]` tickets, including unassigned Open), Analytics (live Overview / Capacity / Inbox; 14-day Categories and Volume), a technician account from Capacity, Handovers (pending), and Settings (routing already populated). VIP mappings and users are admin-only: sign in as `admin@ghost.local` to see the two seeded mappings. Switch to `client@ghost.local` to create a ticket, and to `mid@ghost.local` to open an unassigned ticket (read-only until claim), then claim it and request a handover. The seeded junior already holds three open tickets, its cap, so a claim as `junior@ghost.local` returns 409 until one of them is resolved. Extra clients exist so VIP and owner mix can be tested.

On a fresh database, migrations do not create users. Set both `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` to create the first administrator at API startup; setting only one of the two stops the API at startup. Bootstrap only runs when the users table is empty, so with the demo seed on it is skipped, and it validates the password against the API policy. The count and the insert run in one transaction under a Postgres advisory lock, so replicas that start together create one admin; the others log `bootstrap skipped: users exist`. The first login requires **Update password**. `POST /api/users` requires an existing admin, so the UI cannot create the first account.

Kubernetes keeps `SEED_DEMO: "0"`. Users created later in Settings must **Update password** on first login.

## Demo walkthrough

1. Sign in as `senior@ghost.local`. Browse the queue, filter Inbox / Paused / Breached, and open a seeded ticket.
2. Open Analytics. Overview, Capacity, and Inbox show the current state; changing the date range affects Categories and Volume. Open a technician account from Capacity.
3. Sign in as `client@ghost.local`. Create a ticket, request a category suggestion, and attach an image. You can override the suggested category.
4. Sign in as `mid@ghost.local` (four of five open tickets after the seed). Open an unassigned ticket, claim it, add a comment, suspend/resume it, and request a handover to another technician. Accept the handover from that technician's account. Role caps can block a claim or transfer: `junior@ghost.local` starts at its cap of three, so its claim returns 409.
5. Complete a ticket through resolve, client approval, and close (close is senior+). As its creator or senior+, move a ticket to Trash and restore it.
6. Open Mailpit at [http://localhost:8025](http://localhost:8025) to inspect assignment/comment mail or complete a password reset (a self-claim sends no mail; auto-route, force-assign, a handover accepted or reassigned by a senior, and comments do). Then use the [observability walkthrough](#observability-walkthrough) to inspect the requests behind the demo.
7. Sign in as `admin@ghost.local`. In Settings, check the two seeded VIP mappings, the user list, and the role limits, which only admins can change.

## Console

The console uses a dark layout with role-aware navigation.

| Area | Behavior |
| --- | --- |
| Queue | All / Mine / Inbox / Paused / Breached, search, filters, and bulk trash (rows offer a checkbox only when you created the ticket or are senior+). Polls every 20 seconds while the tab is visible; failed polls preserve existing rows. |
| Ticket | Comments, image attachments, claim, suspend/resume, handovers, and resolve/approve/close. Junior+ may read live tickets; writing the thread requires creator, assignee, or senior+. |
| Trash | Restore or permanently delete individual tickets or a selection. Creator or senior+ only; each bulk call succeeds or fails independently. |
| Analytics | Senior+. Live Overview, Capacity, and Inbox; date-filtered Categories and Volume. Capacity links to technician accounts. |
| Settings | Senior+ manage SLA, business hours, the upload size limit, and routing, and see role limits read-only. Admins also change role limits and manage users and VIP mappings. |
| Account | Profile, workload, tickets, technician activity, password change, and sign out. Login includes first-login password change and password recovery. |

## Platform

| Piece | What it does |
| --- | --- |
| **Category suggest** | `scikit-learn` TF-IDF (English stop words) + Multinomial Naive Bayes on 1227 labeled helpdesk rows — a classifier, not an LLM. Suggests category/subcategory before create; the client can accept or override. Weak scores fall back to `"Other"`. If the ML service fails or is unreachable, the suggestion endpoint answers 503 and the client picks a category by hand; ticket create never calls ML. Tests keep a held-out set (phrases absent from `data.csv`) at ≥65% category accuracy. Retraining is in [`development.md`](development.md#python-ml-service). |
| **Auto-routing & VIP** | Category/subcategory rules assign a technician. VIP client→technician mappings win, still subject to workload limits. |
| **SLA** | Deadlines from `sla_settings` counted in business hours (default Mon–Fri 09:00–17:00, `Europe/Warsaw`). Suspend pauses the clock; resume keeps **remaining** business time. |
| **Workload & RBAC** | Five roles (`client`, `junior`, `mid`, `senior`, `admin`) with concurrent-ticket caps (defaults junior 3, mid 5, senior 10, admin 999). Assign, force-assign, VIP/auto-route, handover accept, and restore from trash check the cap in a transaction. A cap refusal is 409 on claim, force-assign, and handover; auto-route then tries the next candidate or leaves the ticket unassigned, and restore brings the ticket back unassigned. Only staff (junior+) can be assignees. |
| **Handovers** | Formal transfer: request → accept/reject, with senior+ admin resolve. |
| **Lifecycle** | `Open` → `Solved` → `Client Approved` → `Closed`. Analytics treats assigned `Open` as in progress. The creator or senior+ can move a ticket to trash (30 days, then purge) or restore it. |
| **Audit** | Append-only `audit_logs` (no API or query updates or deletes a row) for each ticket action: create, auto-route, claim, unassign, force-assign, suspend, resume, comment, attachment, handover request and outcome, resolve, approve, close, trash, restore. Rows are written after the change, best-effort, and are deleted with the ticket on permanent delete or purge. |
| **Auth** | JWT access (1h, memory) + rotating refresh tokens (60d, `sessionStorage`; the database stores only their SHA-256). Reload keeps the session; closing the tab signs you out. Sign out revokes that refresh token only; the access token in memory is dropped by the SPA but stays valid until it expires (at most 1h). A password reset or any password change (at first login or in Account) ends every session at once, access tokens included, and makes any reset link mailed before it invalid; the user who changed the password gets a new session. Auth endpoints answer 429 `Too many requests` per client IP in three separate classes (login and change-password; forgot and reset; refresh and sign out), plus a per-email limit on login and change-password that treats unknown emails exactly like known ones. Over the forgot-password per-email limit the answer is the same 200, with no mail. Behind a reverse proxy set `TRUSTED_PROXY_CIDRS` (see [`kubernetes.md`](kubernetes.md#secrets-and-configuration)). `GET /api/password-policy` is public; the SPA checklist uses that JSON. |
| **Ticket mail** | After a successful write (not inside the cap+assign lock): create that auto-assigns (VIP/rule), force-assign, and a handover accepted or reassigned by a senior mail the **new assignee**; a comment mails the other party (client ↔ assignee). The actor never gets mail for their own action, so a claim and a handover accepted by its addressee send none. SMTP failure is logged; the ticket still saves. No `SMTP_HOST`: the API still starts and sends nothing. Compose: open **[http://localhost:8025](http://localhost:8025)**. There is no mail on suspend, trash, or close. |
| **Attachments** | JPEG/PNG/WEBP only, detected from the file bytes; a name with another extension (`.exe`, `.svg`, `.html`, …) is refused (415). One file per request, at most 20 per ticket (409). The size limit is the global setting `MAX_UPLOAD_SIZE_BYTES` (default 5242880, i.e. 5 MiB, from migration `009`; senior+ change it in Settings within 1 to 10485760, i.e. 10 MiB); a larger file is 413. It is a database row, not an environment variable. Storage is described under [Attachment storage](#attachment-storage). |
| **Forgot password** | Same 200 for every email (no enumeration). Tokens are SHA-256, 1h TTL, one unused token per user. The JSON never includes `reset_token`. Locally Compose sends a plaintext mail through Mailpit; open **[http://localhost:8025](http://localhost:8025)** and follow `/reset-password?token=…`. The token write and the mail run after the response, so known and unknown emails answer the same way; SMTP errors are logged only. Production (`k8s` ConfigMap `ENV: production`) has no Mailpit; without `SMTP_HOST` the API still starts and still never returns the token. |

SLA remaining time on resume, the assign cap transaction, and refresh-token reuse are spelled out in [`design.md`](design.md) — do not “simplify” those paths without reading it.

## Configuration

### Compose networking

Every published port binds to `127.0.0.1`; set `HOST_BIND_ADDR=0.0.0.0` in the root `.env` to bind all interfaces. The default credentials (Postgres `password`, Grafana `admin` / `admin`) are lab defaults meant for loopback. Opening the SPA from another machine also needs the `VITE_API_URL` build arg and the backend `PUBLIC_URL` in `docker-compose.yml` to name a host that machine can reach. The ML service and Mailpit SMTP (`mailpit:1025`) stay on the Compose network with no host port; only the Mailpit UI is published.

`/api/healthz` pings Postgres and answers 503 when it is unreachable; the Compose healthcheck and the Kubernetes readiness probe use it. `/api/livez` answers 200 `OK` without touching the database; the Kubernetes liveness probe uses it, so a database outage does not restart the API pods.

### Production mode

`ENV=production` requires a JWT secret of at least 32 bytes, an explicit CORS origin, and a non-empty `S3_BUCKET`, and ignores the demo seed. Compose does not run in production mode and needs no S3. The Kubernetes ConfigMap sets `ENV: production`.

### Logs

With `ENV=production` the API writes one JSON stream on stdout at Info level, no log file; otherwise text on stderr (colored on a terminal) at Debug level. `LOG_LEVEL` (`debug`, `info`, `warn`, or `error`, any case) overrides the level; any other value stops the API at startup.

### Attachment storage

Default store is the local folder `./uploads`. Set `S3_BUCKET` (plus endpoint/keys) and bytes go to an S3-compatible bucket instead — same UI. With `ENV=production` the API refuses to start when `S3_BUCKET` is empty; other environments, Compose included, may use the folder. Multiple API replicas need the bucket; the folder serves one instance.

Compose default `up` stays on the folder, mounted from the named volume `uploads_data` at `/app/uploads`, so rebuilding or recreating the API keeps attachments and `docker compose down -v` deletes them.

Optional SeaweedFS:

```bash
docker compose --profile seaweed -f docker-compose.yml -f docker-compose.seaweed.yml up --build -d
```

S3 then listens at `http://localhost:8333`. Stop it with `docker compose --profile seaweed down`; a plain `down` skips profile services, so `remedylog-seaweed` keeps running and the network cannot be removed. The container name is fixed, so a later `--profile seaweed up` from another Compose project or checkout fails with a name conflict (the same project reuses the container).

### Mail (SMTP)

SMTP is optional and best-effort. Without `SMTP_HOST`, password recovery still returns the same response but delivers no mail, and ticket mail is skipped. Locally the server is Mailpit.

- With `SMTP_HOST` set, `SMTP_FROM` is required and `SMTP_PORT` (1-65535) defaults to `1025` whatever `SMTP_TLS` is (set `587` or `465` yourself).
- `SMTP_TLS` is `starttls` (STARTTLS required; the send fails if the server does not offer it), `tls` (implicit TLS), `none` (never TLS), or empty (STARTTLS when the server offers it, else plain text; what Mailpit gets).
- `SMTP_USERNAME` and `SMTP_PASSWORD` enable AUTH PLAIN; set both or neither. Credentials are never sent unencrypted to a host other than `localhost`, `127.0.0.1`, or `::1`. The server certificate is always verified against `SMTP_HOST` (TLS 1.2 or later).
- An unknown `SMTP_TLS`, an invalid `SMTP_PORT`, a missing `SMTP_FROM`, only one of the two credentials, or `SMTP_TLS=none` with credentials for a remote host stops the API at startup.
- Each send is bounded by the caller's context, or 30 s when that context has no deadline. An AUTH failure is logged with the server's reply code only.

## Observability

Prometheus, Grafana, and Mailpit are **Compose only**. They are not in [`k8s/`](../k8s/). On the cluster you get Jaeger and in-cluster `/metrics` (not on the HTTPRoute).

| Piece | Compose | Kubernetes |
| --- | --- | --- |
| Prometheus | [http://localhost:9090](http://localhost:9090) | — |
| Grafana | [http://localhost:3000](http://localhost:3000) — `admin` / `admin` (set `GRAFANA_ADMIN_PASSWORD` in `.env` to change the password; it applies when Grafana first creates its volume). Datasource Prometheus and the home dashboard **RemedyLog** are provisioned. | — |
| Mailpit | [http://localhost:8025](http://localhost:8025) — reset mail **and** ticket notices (assignment by someone else, comment). SMTP is inside the compose network. | — (no `SMTP_HOST`; forgot-password still 200, no token in JSON; ticket mail is skipped) |
| Jaeger | [http://localhost:16686](http://localhost:16686) | `k8s/base/jaeger.yaml` (in memory, at most 20000 traces) |
| `/metrics` | [http://localhost:8080/metrics](http://localhost:8080/metrics) | cluster-internal (not on the HTTPRoute) |
| `/debug/pprof/` | senior+ on the API | cluster-internal, senior+ |

### Observability walkthrough

The Prometheus datasource and the **RemedyLog** dashboard are provisioned from [`grafana/`](../grafana/). No manual dashboard setup is needed. The dashboard contains HTTP request rate, HTTP p95 latency, HTTP 5xx rate, active tickets, ML categorize rate and p95 latency, Go goroutines, and process RSS.

1. Start Compose and open [Prometheus targets](http://localhost:9090/targets). Check that `remedylog_backend` and `remedylog_ml` are `UP`. Scrapes run every 15 seconds.
2. Use the console for a few minutes: browse tickets, request category suggestions, claim a ticket, and post comments. Demo seed data populates application Analytics; Prometheus records traffic and process metrics after startup.
3. Open the [RemedyLog dashboard](http://localhost:3000/d/remedylog) with `admin` / `admin`, select the last 15 minutes, and refresh. Rate and p95 panels use five-minute windows and need multiple scrapes. **HTTP 5xx rate** and **ML categorize rate** show 0 while their target is up and idle, and a gap when the backend or ML service is down or not scraped (up to five minutes later if it served requests just before). **ML categorize latency p95** stays empty until category requests have been made.
4. Open [Jaeger](http://localhost:16686), find a recent request, and inspect its spans. A category suggestion exercises the API-to-ML path.

For a recorded demo, show request rate, API/ML latency, and one trace while explaining the actions that produced them. These observations describe local demo traffic; they are not a load-test result or a production SLA guarantee.
