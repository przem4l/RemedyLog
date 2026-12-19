# Development

Toolchain versions, the local check scripts that mirror CI, and how to run each service outside Compose.

Local checks use the versions CI reads: Go 1.27.5 (`toolchain` line in `backend-core/go.mod`), Node.js 26.15.0 (`frontend/.nvmrc`), and Python 3.14.11 (`service-ml/.python-version`). With the default `GOTOOLCHAIN=auto`, an older local `go` downloads Go 1.27.5 on first use; `scripts/ci-go` prints the Go it runs with. `scripts/ci-web` and `scripts/ci-ml` warn when the local Node major or Python minor version differs. Go tests that use PostgreSQL (database integration tests and API tests that run the real router) start it through Testcontainers, one container per test package, and require a running Docker daemon.

## Clone

```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
cp .env.example .env
```

## Tools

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

## Check scripts

`scripts/` holds check-only scripts that mirror the jobs in [`.github/workflows/ci.yaml`](../.github/workflows/ci.yaml). They do not run formatters in write mode and do not install packages into the project (`ci-scan` keeps its pip-audit venv in its own cache). Run them from any directory:

| Script | What it runs |
| --- | --- |
| `scripts/check-versions` | Fails when a Dockerfile base-image tag differs from the `go.mod` `toolchain` line, `.nvmrc`, or `.python-version`; when a `setup-go`, `setup-node`, or `setup-python` step in `ci.yaml` does not read exactly those files; when the staticcheck or gosec version in `ci.yaml` differs from the pin in `scripts/ci-go`, or the sqlc or mockgen version from the pin in `scripts/ci-gen`; or when a `newTag` in `k8s/base/kustomization.yaml` differs from `VERSION`. |
| `scripts/ci-go` | gofmt check, `go vet`, staticcheck, gosec, `go test -cover`, and a build of `./cmd/api`. Needs Docker for Testcontainers. |
| `scripts/ci-ml` | `black --check`, flake8, and pytest, inside an active virtualenv or `service-ml/.venv`. |
| `scripts/ci-web` | `npm run format:check` (Prettier), `npm run lint` (ESLint), `npm run typecheck` (`tsc --noEmit`), `npm test` (Vitest), and `npm run build`. Needs `frontend/node_modules` from `npm ci`. |
| `scripts/ci-gen` | Regenerates sqlc code and mocks in place, then fails if `backend-core/internal/database` or `backend-core/internal/mlclient` differs from the Git index or has untracked files. CI job `backend-generated`. |
| `scripts/ci-all` | `check-versions`, `ci-gen`, `ci-go`, `ci-ml`, and `ci-web` in that order. |
| `scripts/ci-scan` | The scan jobs of CI (see [`ci-cd.md`](ci-cd.md)): gitleaks, hadolint, actionlint, kubeconform, govulncheck, `npm audit`, pip-audit; `--images` adds the trivy image scans. Needs Docker and the network; not part of `ci-all`. Installs pip-audit into a venv and keeps that venv and the trivy database under `${XDG_CACHE_HOME:-~/.cache}/remedylog-ci`. |

The build steps in `ci-go` and `ci-web` have no CI step of their own; the `images` job builds the API and the SPA inside their Dockerfiles.

## Go backend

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

## Python ML service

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

## React frontend

```bash
cd frontend
npm ci
npm test
npx prettier --check .
npx eslint .
npx tsc --noEmit
npm run dev
```

`npm run dev` serves Vite at [http://localhost:5173](http://localhost:5173) and proxies `/api` to `http://localhost:8080`. With `VITE_API_URL` empty the SPA calls relative `/api` paths through that proxy; a non-empty `VITE_API_URL` makes the browser call that origin directly, so the API's `CORS_ORIGIN` must allow the SPA origin (`http://localhost:5173`). Compose frontend stays on [http://localhost:8081](http://localhost:8081) and builds the image with `VITE_API_URL=http://localhost:8080`.

## Repository layout

| Path | Contents |
| --- | --- |
| `backend-core/cmd/api/` | HTTP routes, handlers, middleware, routing, mail, bootstrap, and demo seed |
| `backend-core/internal/` | Auth, business-hours SLA, attachment stores, ML client, request IDs, build metadata, and generated database code |
| `backend-core/sql/` | Goose migrations and sqlc query sources |
| `frontend/src/` | React pages, components, API client, domain helpers, and CSS |
| `frontend/tests/` | Vitest tests for client behavior and UI/domain rules |
| `service-ml/app/` | FastAPI service, classifier, training code, and dataset |
| `service-ml/tests/` | API, training, classification, and held-out accuracy tests |
| `grafana/`, `prometheus.yml` | Provisioned dashboard, datasource, and scrape configuration |
| `k8s/` | Kustomize base (`k8s/base/`: deployment, storage, networking, migration, and backup manifests), the kind overlay (`k8s/overlays/local/`), and the Secret template |
| `scripts/` | Local check scripts that mirror CI (`check-versions`, `ci-go`, `ci-ml`, `ci-web`, `ci-gen`, `ci-all`, `ci-scan`) and `publish-image`, which CD uses to push images |
| `docs/` | This guide, [`usage.md`](usage.md), [`kubernetes.md`](kubernetes.md), [`ci-cd.md`](ci-cd.md), [`architecture.md`](architecture.md) (components, deployment, flows, trade-offs), and [`design.md`](design.md) (invariants) |
| `docker-compose.yml`, `docker-compose.seaweed.yml`, `compose/` | Local stack and the optional SeaweedFS S3 configuration |
| `.github/` | CI and CD workflows, Dependabot |
| `CHANGELOG.md`, `VERSION` | Release history and the current SemVer, which is also the published image tag |

## Pull requests

Fork the repository and open a pull request against `main`. All 16 CI checks must pass before it can merge (see [Branch protection](ci-cd.md#branch-protection)); `scripts/ci-all` plus `scripts/ci-scan --images` run the same checks locally.
