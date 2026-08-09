<h1 align="center">RemedyLog</h1>
<p align="center">
  <img src="https://github.com/przem4l/remedylog/actions/workflows/ci.yaml/badge.svg" alt="CI">
</p>

<p align="center">
  <em>An intelligent, microservice-based Helpdesk and ITSM system powered by Go and Python ML.</em>
</p>

## Description

RemedyLog is a robust IT Service Management (ITSM) platform designed to handle support tickets efficiently. It features a high-performance, concurrent business core built in Go and an analytical machine learning service in Python, seamlessly orchestrated with Docker.

## Motivation

Managing a flood of IT support tickets is a chaotic experience for many teams. Often, tickets are miscategorized, SLAs (Service Level Agreements) are breached, and individual technicians get overwhelmed with too much work. I built RemedyLog to solve this.

By integrating a custom machine learning model to automatically categorize tickets, category/subcategory auto-routing with VIP mappings, and enforcing strict workload limits for technicians, RemedyLog ensures that every issue is organized, prioritized, and routed to the right person instantly.

## Quick Start

The easiest way to get RemedyLog running locally is by using Docker Compose.

### 1. Clone the repository
```bash
git clone https://github.com/przem4l/remedylog.git
cd remedylog
```

### 2. Start the services
```bash
docker compose up --build -d
```
This single command spins up the Go Backend API (port `8080`), the Python ML Service (port `8000`), a PostgreSQL database (port `5433`), runs goose migrations, plus Prometheus, Grafana, and Jaeger.

### 3. Verify it's running
```bash
curl http://localhost:8080/api/healthz
curl http://localhost:8000/api/healthz
```

## Usage & Features

RemedyLog goes beyond simple CRUD operations and offers advanced ITSM functionality:

- **AI-Assisted Categorization:** The Python microservice uses `scikit-learn` (TF-IDF Vectorizer + Naive Bayes) to analyze ticket descriptions and suggest accurate categories.
- **Smart Auto-Routing & VIPs:** Automatically assign tickets to technicians based on category/subcategory rules or strict VIP client-to-technician mappings.
- **Dynamic SLA Tracking:** Calculates service deadlines based on priority and configurable business hours. The timer intelligently pauses when tickets are suspended.
- **Workload Limits & RBAC:** Features 5 hierarchical roles (`client`, `junior`, `mid`, `senior`, `admin`), each with customizable concurrency limits to prevent technician burnout.
- **Formal Ticket Handovers:** A structured process for transferring tickets between technicians, with required accept/reject flows and admin overrides.
- **Immutable Audit Logs:** Every action taken on a ticket is permanently recorded to ensure full traceability and accountability.

## Contributing & Local Development

If you'd like to contribute, run the services locally for development, or run the test suites:

### Go Backend (Core)
```bash
cd backend-core

# Run the test suite with coverage
go test -cover ./...

# Style checks (same as CI)
test -z "$(go fmt ./...)"
go vet ./...
staticcheck ./...

# Build the compiled binary
go build -o api ./cmd/api
```

### Python ML Service
```bash
cd service-ml

# Install dependencies
pip install -r requirements.txt
pip install -r requirements-dev.txt

# Run the test suite
python -m pytest

# Run the formatting and linting (same as CI)
black --check app/ tests/
flake8 app/ tests/ --count --max-line-length=88 --show-source --statistics
```

If you'd like to contribute, please fork the repository and open a pull request to the `main` branch.

## License

This project is licensed under the MIT License.
