# Security Policy

## Supported Versions

| Version / Branch | Supported |
| :--- | :--- |
| `main` / Latest release | Yes |
| Older snapshots | No |

---

## Reporting a Vulnerability

**Please do NOT open public GitHub issues for security vulnerabilities.**

Report vulnerabilities privately through [GitHub private vulnerability reporting](https://github.com/Abhisheksinha1506/aionis-fork/security/advisories/new). You need a GitHub account.

Please include:
* A clear description of the vulnerability and its potential impact.
* Minimal reproduction steps, proof-of-concept requests, or affected file paths.

### Response SLA Targets
* **Initial acknowledgment:** Within **48 hours**
* **Triage & severity assessment:** Within **5 business days**

---

## Security Architecture & Scope

The following security boundaries are in scope for **Aionis**:

* **Multi-Tenant Isolation:** Strict `project_id` scoping across all PostgreSQL tables and Neo4j graph nodes/edges (`<project_id>:<session_id>`), with `X-Project-ID` header spoofing rejected (`403 Forbidden`) for `aionis_live_...` / `aionis_live_...` API keys.
* **API Key Authentication:** Per-project `aionis_live_...` keys stored exclusively as SHA-256 hashes, and constant-time comparison (`subtle.ConstantTimeCompare`) for `AIONIS_CLUSTER_API_KEY`.
* **Agent Identity:** A key created with an `agent_id` can act only as that agent. Keys without one can act as every agent in their project, so agent permissions and agent groups separate agents only when each agent has its own bound key.
* **Encryption at Rest (BYOK):** Per-project OpenAI API keys encrypted with AES-256-GCM (`AIONIS_ENCRYPTION_KEY`) and masked on `GET /control/v1/project/settings`.
* **Webhook Verification:** HMAC-SHA256 signature verification (with timestamp tolerance for Stripe and constant-time comparison for Stripe & Razorpay) and `billing_webhook_events` idempotency.
* **Production Startup Guardrails:** Non-dev startup rejects empty or default `AIONIS_CLUSTER_API_KEY` values unless `AIONIS_ALLOW_DEFAULT_AUTH=true` or `AIONIS_DEV_MODE=true` is explicitly set.
