# Aionis SaaS Architecture & Implementation Blueprint

This document summarizes the open-core SaaS architecture implemented in **Aionis** (`https://api.aionis.dev` | `https://github.com/aionis-ai/aionis`).

## 1. Persistent AI Worker (`internal/knowledge/python/worker_server.py`)
* Replaces per-request Python subprocess spawning with a long-lived FastAPI service (`:8091`) loading `all-MiniLM-L6-v2` and the Neo4j async driver once at startup.
* Go clients (`internal/knowledge/client.go`, `internal/numa/embedding.go`) communicate over pooled `http.Client` connections configured via `AIONIS_WORKER_URL`.

## 2. Multi-Tenant Isolation (`internal/tenant/`, `database_setup.sql`)
* Control-plane tables: `organizations`, `projects`, `project_api_keys`, `project_settings`, `project_usage_daily`, and `billing_webhook_events`.
* All tenant data tables (`users`, `agents`, `agent_groups`, `session_types`, `sessions`, `agent_interaction_logs`, `messages`, `facts`, `message_embeddings`, `fact_embeddings`) are scoped by `project_id UUID`, defaulting to `00000000-0000-0000-0000-000000000001` for single-tenant OSS self-hosting.
* Neo4j graph nodes and edges are isolated via `project_id` and namespaced `group_id` (`<project_id>:<session_id>`).

## 3. Auth, Quotas & Metering (`internal/controlplane/`, `internal/metering/`, `internal/server/`)
* Per-project `aionis_live_...` keys (plus legacy `aionis_live_...` keys) are stored as SHA-256 hashes and resolved in `AccessControlMiddleware` (spoofed `X-Project-ID` headers are rejected with `403`).
* `QuotaEnforcementMiddleware` enforces per-project rate limits (`429`) and freemium/pro message & monthly episode caps (`402`):
  * **Free:** `10,000` messages, `2,500` monthly episodes, `60` req/min.
  * **Pro:** `250,000` messages, `50,000` monthly episodes, `600` req/min.
* `InteractionLoggingMiddleware` atomically increments `project_usage_daily` counters.

## 4. Billing, BYOK & Remote MCP (`internal/billing/`, `internal/mcp/`)
* **Billing Webhooks:** `POST /billing/v1/webhooks/stripe` and `POST /billing/v1/webhooks/razorpay` verify HMAC-SHA256 signatures and update `organizations.plan_tier` idempotently.
* **BYOK Embeddings:** `PUT /control/v1/project/settings` encrypts project OpenAI keys with AES-256-GCM (`AIONIS_ENCRYPTION_KEY`), and `DynamicEmbeddingService` routes per-request embeddings to OpenAI when configured.
* **Remote MCP Gateway:** `internal/mcp/server.py --transport sse --port 8092` forwards `Authorization: Bearer aionis_live_...` headers to `cmd/aionis-server`.
