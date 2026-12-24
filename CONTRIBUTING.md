# Contributing to Aionis

Thank you for your interest in contributing to **Aionis** ([`github.com/Abhisheksinha1506/aionis-fork`](https://github.com/Abhisheksinha1506/aionis-fork))!  
For architecture and quick-start details, see [README.md](README.md) and [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

---

## Local Development Setup

### Prerequisites
* **Go:** `1.26+` (matching `go.mod`)
* **Python:** `3.11+`
* **Docker & Docker Compose**

### 1. Start Dependencies

```bash
docker compose up -d postgres neo4j worker
docker exec aionis_postgres psql -U aionis -d aionis -c "CREATE EXTENSION IF NOT EXISTS vector;"
docker exec -i aionis_postgres psql -U aionis -d aionis < database_setup.sql
```

### 2. Run the Go API Server Locally

```bash
AIONIS_DEV_MODE=true go run ./cmd/aionis-server
```

---

## Pre-PR Verification Commands

Every pull request must pass the same checks configured in [.github/workflows/ci.yml](.github/workflows/ci.yml):

```bash
# Go static analysis, race-checked tests, and binary build
go vet ./...
go test -count=1 -race ./...
go build -o bin/aionis-server ./cmd/aionis-server

# Python byte-compilation and unit tests
find . -name '*.py' -not -path './.venv*' -exec python3 -m py_compile {} +
python3 -m unittest internal/mcp/tools/test_validation.py internal/mcp/test_auth_forwarding.py
```

---

## Repository Layout

* `cmd/aionis-server` — Go HTTP server entrypoint.
* `internal/server` — Gin router, middleware (`AccessControlMiddleware`, `QuotaEnforcementMiddleware`, `InteractionLoggingMiddleware`), and HTTP handlers.
* `internal/controlplane` — Organizations, projects, SHA-256 hashed API keys (`aionis_live_...`), and AES-256-GCM BYOK secret encryption.
* `internal/metering` — Per-project rate limiting and `project_usage_daily` quota tracking.
* `internal/billing` — Stripe and Razorpay HMAC-SHA256 webhook verification and idempotent plan synchronization.
* `internal/memory` — PostgreSQL + `pgvector` conversation and fact storage.
* `internal/knowledge` — Knowledge-graph-enhanced memory service and pooled HTTP client for the Python worker (`internal/knowledge/python/worker_server.py`).
* `internal/numa` — Embedding services (`OpenAIEmbeddingService`, `SentenceTransformersEmbeddingService`, `DynamicEmbeddingService`) and temporal graph operations.
* `internal/mcp` — Model Context Protocol server (`stdio`, `sse`, `streamable-http`) and `aionis_client.py`.

---

## Pull Request Guidelines

* Keep pull requests focused, small, and well-scoped.
* **Tests required:** Any change to auth, tenant isolation (`project_id`), Postgres/Neo4j stores, metering, or billing must include unit/handler tests.
* **No hardcoded secrets:** Never commit API keys, encryption keys, or webhook secrets.
* **Backward compatibility:** Preserve support for legacy `AIONIS_*` environment variable fallbacks alongside `AIONIS_*`, and legacy `aionis_live_` API key prefixes alongside `aionis_live_`.
