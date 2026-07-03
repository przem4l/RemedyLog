# RemedyLog

RemedyLog is an intelligent helpdesk and IT Service Management (ITSM) system designed with a microservices architecture. The platform features a high-performance, concurrent business core built in Go and an analytical machine learning service powered by Python. The entire ecosystem is orchestrated natively inside a Kubernetes cluster to ensure enterprise-grade scalability, observability, and robust deployment pipelines.

## Tech Stack

- **Backend Core:** Go (go-chi/chi, SQLC)
- **AI/ML Service:** Python (FastAPI, scikit-learn, Embeddings)
- **Database:** PostgreSQL (with pgvector extension)
- **Orchestration & DevOps:** Kubernetes, Docker, GitHub Actions
- **Observability:** OpenTelemetry, Prometheus, Grafana, Jaeger

## Project Structure

```text
remedylog/
├── .github/
│   └── workflows/
│       └── ci.yml             # GitHub Actions CI workflow for TDD
├── backend-core/              # Go Microservice
│   ├── cmd/
│   │   └── api/
│   │       └── main.go        # Go application entry point
│   ├── internal/              # Private application and business logic
│   │   ├── db/                # Auto-generated SQLC database code
│   │   └── ticket/            # Ticket domain logic and TDD tests
│   ├── sql/
│   │   ├── schema/            # Database migration files (.sql)
│   │   └── queries/           # SQL queries for SQLC (.sql)
│   ├── go.mod
│   └── sqlc.yaml              # SQLC configuration file
├── service-ml/                # Python FastAPI Microservice
│   ├── app/
│   │   ├── main.py            # FastAPI entry point
│   │   └── models/            # ML models and prediction logic
│   ├── tests/                 # Python tests
│   └── requirements.txt
├── k8s/                       # Kubernetes Manifests
│   ├── base/                  # Shared ConfigMaps and Secrets
│   ├── backend-core/          # K8s Deployment & Service for Go
│   └── service-ml/            # K8s Deployment & Service for Python
├── docker-compose.yml         # Local database and infrastructure helper
└── README.md