# Aionis

**Multi-tenant shared memory and temporal knowledge graph infrastructure for AI agents.**

[![License: AGPL v3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](https://www.gnu.org/licenses/agpl-3.0)

* **Website / Cloud API:** `https://api.aionis.dev`
* **Repository:** `https://github.com/aionis-ai/aionis`

---

## Overview

**Aionis** gives single-agent apps and multi-agent fleets a unified, permissioned memory layer combining:

* **Hybrid Vector + Graph Storage:** PostgreSQL with `pgvector` (`VECTOR(384)`) for conversation history and semantic search, paired with Neo4j for temporal entity/relationship knowledge graphs (`ValidAt`, `InvalidAt`, `ExpiredAt`).
* **Persistent Python AI Worker:** A warm FastAPI service (`internal/knowledge/python/worker_server.py`) that loads `all-MiniLM-L6-v2` and the Neo4j async driver once at startup.
* **Multi-Tenant Control Plane & Quotas:** Organization/project isolation (`project_id`), SHA-256 hashed `aionis_live_...` API keys (with `aionis_live_...` backward compatibility), per-project rate limiting (`429`), and freemium/pro quota enforcement (`402`).
* **BYOK Embeddings:** Optional per-project OpenAI API keys encrypted at rest with AES-256-GCM (`PUT /control/v1/project/settings`), falling back to the local `all-MiniLM-L6-v2` worker.
* **Remote & Local MCP Gateway:** Built-in Model Context Protocol server (`internal/mcp/server.py`) supporting local `stdio` and remote authenticated `sse` / `streamable-http` on port `8092`.
* **Billing Webhooks:** Signature-verified, idempotent Stripe and Razorpay subscription webhooks.

---

## Architecture

```text
Clients (SDKs / curl / Claude Desktop / Cursor / Claude Code)
   │
   ├──► MCP Gateway (:8092, SSE / Streamable HTTP) ──┐
   │                                                  ▼
   └──► Aionis Go API Server (:8080, ./cmd/aionis-server)
           ├── PostgreSQL + pgvector (:5432)  [tenants, sessions, messages, embeddings, usage]
           ├── Persistent Python Worker (:8091) [all-MiniLM-L6-v2 + Neo4j extraction]
           └── Neo4j (:7687)                  [temporal knowledge graph]
```

---

## Quick Start (Docker Compose)

### 1. Clone the repository

```bash
git clone https://github.com/aionis-ai/aionis.git
cd aionis
```

### 2. Start all services

```bash
docker-compose up -d
docker-compose ps
```

This starts:
* `aionis_postgres` (`pgvector/pgvector:pg15` on `:5432`)
* `aionis_neo4j` (`neo4j:latest` on `:7474` / `:7687`)
* `aionis_worker` (FastAPI worker on `:8091`)
* `aionis_server` (Go API server on `:8080`)
* `aionis_mcp_gateway` (Remote SSE MCP gateway on `:8092`)

### 3. Initialize the database schema

```bash
docker exec aionis_postgres psql -U aionis -d aionis -c "CREATE EXTENSION IF NOT EXISTS vector;"
docker exec -i aionis_postgres psql -U aionis -d aionis < database_setup.sql
```

### 4. Verify health

```bash
curl http://localhost:8080/health
curl http://localhost:8091/health
```

---

## Local Development (Without Docker for Go/Python)

```bash
# 1. Start Postgres + Neo4j only
docker-compose up -d postgres neo4j
docker exec aionis_postgres psql -U aionis -d aionis -c "CREATE EXTENSION IF NOT EXISTS vector;"
docker exec -i aionis_postgres psql -U aionis -d aionis < database_setup.sql

# 2. Install Python dependencies and start the persistent worker
python3 -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
AIONIS_ALLOW_DEFAULT_AUTH=true python -m uvicorn internal.knowledge.python.worker_server:app --host 127.0.0.1 --port 8091

# 3. Build and run the Go server (in a second terminal)
go build -o aionis-server ./cmd/aionis-server
AIONIS_ALLOW_DEFAULT_AUTH=true ./aionis-server
```

Open the embedded Register Console at `http://localhost:8080/console/`.

---

## API Usage

### 1. Self-Serve Signup & Project API Key

```bash
curl -X POST http://localhost:8080/control/v1/signup \
  -H "Content-Type: application/json" \
  -d '{"name":"Acme AI","owner_email":"dev@acme.ai"}'
```

Response returns your one-time `aionis_live_...` API key:

```json
{
  "organization": { "id": "...", "plan_tier": "free" },
  "project": { "id": "...", "name": "Default Project" },
  "api_key": "aionis_live_..."
}
```

New organizations always start on the `free` plan. Verified billing webhooks change the plan. Each new project gets a `default` agent group and a `default` session type; add agents to the group before they use that session type.

### 2. Control Plane Endpoints (Authenticated via `Bearer aionis_live_...`)

* `GET /control/v1/usage` — View current plan tier, stored messages, monthly episodes, and remaining quota.
* `POST /control/v1/api-keys` — Create an additional project API key. Defaults to the `session:rw` scope.
* `DELETE /control/v1/api-keys/:keyId` — Revoke a project API key.
* `GET /control/v1/project/settings` — Check BYOK embedding status (`has_openai_key`).
* `PUT /control/v1/project/settings` — Store an AES-256-GCM encrypted `openai_api_key` and `embedding_model`.
* `GET /control/v1/billing` — View `plan_tier`, `billing_status`, `current_period_end`, and portal/checkout URLs.

API key scopes are enforced:

| Scope | Allows |
| :--- | :--- |
| `session:rw` | `/sessions/v1/*` and `GET /control/v1/usage` |
| `cluster:admin` | `/cluster/v1/*`, `/console/api/*` and `/control/v1/*` |

The signup key holds both scopes. `AIONIS_CLUSTER_API_KEY` cannot call session endpoints. On a self-hosted single-tenant server, use it to create a key for the default project:

```bash
curl -X POST http://localhost:8080/control/v1/api-keys \
  -H "Authorization: Bearer $AIONIS_CLUSTER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"agents","scopes":["session:rw"]}'
```

### 3. Cluster & Session Endpoints

* **Cluster Management (`/cluster/v1/*`):** `users`, `agents`, `agent-groups`, `session-types`, `sessions`, and `monitoring`.
* **Session Memory (`/sessions/v1/:sessionId/memories/*`):** `GET /`, `POST /`, `GET /search`, `DELETE /` (requires `?agent_id=...&user_id=...`).
  * One write holds 1 to 30 messages of at most 50,000 bytes each.
  * `GET /search` takes `q` (or `query`, 1,000 bytes at most), `limit` (100 at most) and `min_score` (0 to 1). It searches every agent's messages in the session. A message matches if it contains all the words, or if its meaning is close enough to the query. `min_score` below 0.3 is treated as 0.3. `facts` holds matching knowledge graph entries.
  * `DELETE /` without a body deletes all of the agent's messages in the session. Send `{"message_uuids":["..."]}` to delete only those messages. Both forms also remove the derived knowledge graph data and return `deleted_count`.
* **Session Knowledge (`/sessions/v1/:sessionId/knowledge/*`):** `GET /`, `POST /`, `PUT /`, `DELETE /`.

```bash
curl -X POST "http://localhost:8080/sessions/v1/sess-1/memories/?agent_id=researcher&user_id=user-1" \
  -H "Authorization: Bearer aionis_live_YOUR_KEY" \
  -H "Content-Type: application/json" \
  -d '{"messages":[{"role":"user","content":"Acme Corp signed a Q4 enterprise deal."}]}'
```

### 4. Billing Webhooks

* `POST /billing/v1/webhooks/stripe` — Verified via `Stripe-Signature` (`AIONIS_STRIPE_WEBHOOK_SECRET`).
* `POST /billing/v1/webhooks/razorpay` — Verified via `X-Razorpay-Signature` (`AIONIS_RAZORPAY_WEBHOOK_SECRET`).

---

## Official SDKs

* **Python (`aionis`):** [sdks/python](sdks/python/README.md) — Sync (`AionisClient`) & Async (`AsyncAionisClient`) clients.
* **TypeScript (`@aionis/sdk`):** [sdks/typescript](sdks/typescript/README.md) — Zero-dependency native `fetch` client for Node 18+, Bun, Deno, and browsers.

---

## MCP Integration

Aionis exposes 8 MCP tools (`get_memory`, `add_memory`, `search_memory`, `delete_memory`, `search_knowledge`, `create_knowledge`, `update_knowledge`, `delete_knowledge`).

### Remote Hosted MCP Gateway (Claude Desktop / Cursor / Claude Code)

Connect directly to the SSE/HTTP gateway (`https://api.aionis.dev/mcp` or `http://localhost:8092/sse`) with your `aionis_live_...` key:

```json
{
  "mcpServers": {
    "aionis": {
      "url": "https://api.aionis.dev/mcp",
      "headers": {
        "Authorization": "Bearer aionis_live_YOUR_KEY"
      }
    }
  }
}
```

### Local `stdio` MCP Server

```json
{
  "mcpServers": {
    "aionis": {
      "command": "python",
      "args": ["-m", "internal.mcp.server", "--transport", "stdio"],
      "env": {
        "AIONIS_BASE_URL": "http://localhost:8080",
        "AIONIS_API_KEY": "aionis_live_YOUR_KEY"
      }
    }
  }
}
```

---

## Key Environment Variables

All `AIONIS_*` variables also support legacy `AIONIS_*` fallbacks.

| Variable | Default | Description |
| :--- | :--- | :--- |
| `AIONIS_HTTP_PORT` | `8080` | API server port |
| `AIONIS_DB_HOST` / `AIONIS_DB_PORT` | `localhost` / `5432` | PostgreSQL connection |
| `AIONIS_DB_USER` / `AIONIS_DB_PASSWORD` / `AIONIS_DB_NAME` | `aionis` / `aionis_pass` / `aionis` | PostgreSQL credentials |
| `AIONIS_DB_SSLMODE` | `disable` | `require` encrypts the connection. `verify-full` also checks the server certificate and host name. Managed databases such as Neon need one of these |
| `AIONIS_NEO4J_URI` / `AIONIS_NEO4J_USERNAME` / `AIONIS_NEO4J_PASSWORD` | `bolt://localhost:7687` / `neo4j` / `password` | Neo4j connection |
| `AIONIS_WORKER_URL` | `http://127.0.0.1:8091` | Persistent Python FastAPI worker URL |
| `AIONIS_WORKER_SECRET` | `""` | Shared secret between the API server and the worker. Set the same value on both; neither starts without it unless `AIONIS_ALLOW_DEFAULT_AUTH=true` |
| `AIONIS_CLUSTER_API_KEY` | `aionis_cluster_default_key` | Super-admin / OSS fallback key |
| `AIONIS_ALLOW_DEFAULT_AUTH` | `false` | Local development only. Allows the default cluster key, no worker secret, and session calls without an API key (default project) |
| `AIONIS_API_KEY` | `""` | API key for the local `stdio` MCP server. The HTTP gateway ignores it and uses each caller's own `Authorization` header |
| `AIONIS_ENCRYPTION_KEY` | `""` | AES-256-GCM secret for BYOK OpenAI keys |
| `AIONIS_OPEN_SIGNUP` / `AIONIS_SIGNUP_SECRET` | `true` / `""` | Control self-serve `/control/v1/signup` |
| `AIONIS_STRIPE_WEBHOOK_SECRET` | `""` | Stripe HMAC-SHA256 webhook secret |
| `AIONIS_RAZORPAY_WEBHOOK_SECRET` | `""` | Razorpay HMAC-SHA256 webhook secret |
