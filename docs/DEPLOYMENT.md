# Production Deployment Guide (Linux VPS / Cloud VM)

This guide deploys **Aionis** behind **Caddy** with automatic Let's Encrypt TLS (`https://api.example.com`), zero exposed internal ports (`8080`, `8091`, `8092`, `5432`, `7687` remain strictly on `aionis_network`), and flexible database selection (bundled `pgvector` + `neo4j` or managed Neon/Supabase + Neo4j AuraDB).

Replace `api.example.com` with your own domain in every command below.

---

## 1. DNS & Firewall Setup

1. Point an `A` (and optional `AAAA`) record for `api.example.com` to your VPS public IP.
2. Open only ports `22` (SSH), `80` (ACME HTTP-01 + redirect), and `443` (HTTPS/HTTP3) on your firewall:
   ```bash
   sudo ufw allow 22/tcp
   sudo ufw allow 80/tcp
   sudo ufw allow 443/tcp
   sudo ufw allow 443/udp
   sudo ufw enable
   ```

---

## 2. Generate Secrets & Configure `.env.prod`

```bash
cp .env.prod.example .env.prod

# Generate strong 32-byte hex secrets for each key:
openssl rand -hex 32  # AIONIS_CLUSTER_API_KEY
openssl rand -hex 32  # AIONIS_ENCRYPTION_KEY (AES-256-GCM for BYOK OpenAI keys)
openssl rand -hex 32  # AIONIS_SIGNUP_SECRET
openssl rand -hex 32  # AIONIS_WORKER_SECRET (shared by aionis-server and the worker)
```

`AIONIS_WORKER_SECRET` is required. When upgrading an existing deployment, add it to `.env.prod` before restarting, or the stack will not start.

Set the address and image source as well:

- `AIONIS_DOMAIN`: your API domain, for example `api.example.com`. Required. Caddy requests the TLS certificate for it.
- `GITHUB_REPOSITORY_OWNER`: the lowercase GitHub account whose images you pull from `ghcr.io`. Defaults to `abhisheksinha1506`. Change it if you publish images from your own fork.

Edit `.env.prod` with your generated secrets, webhook secrets (`AIONIS_STRIPE_WEBHOOK_SECRET`, `AIONIS_RAZORPAY_WEBHOOK_SECRET`), and database credentials.

---

## 3. Initialize the Database & Start the Stack

### Option A: Managed Databases (Neon / Supabase Postgres + Neo4j AuraDB)

1. Enable `pgvector` and apply `database_setup.sql` on your managed Postgres instance:
   ```bash
   psql "$DATABASE_URL" -c "CREATE EXTENSION IF NOT EXISTS vector;"
   psql "$DATABASE_URL" -f database_setup.sql
   ```
2. Set `AIONIS_DB_SSLMODE` in `.env.prod`. It defaults to `disable`, which managed databases usually refuse.
   - `verify-full` encrypts the connection and checks the server's identity. Use it when the provider's certificate comes from a public authority, as with Neon.
   - `require` encrypts the connection but does not check the server's identity. Use it when the provider signs with its own private authority.
3. Start the production stack using pre-built GHCR images (or pass `--build` to build locally from `Dockerfile`):
   ```bash
   # Pull pre-built immutable images from ghcr.io
   docker compose -f docker-compose.prod.yml --env-file .env.prod pull
   docker compose -f docker-compose.prod.yml --env-file .env.prod up -d

   # Or build locally from Dockerfile
   docker compose -f docker-compose.prod.yml --env-file .env.prod up -d --build
   ```

### Option B: Bundled Local Databases (`--profile bundled-db`)

1. Start Postgres and Neo4j first:
   ```bash
   docker compose -f docker-compose.prod.yml --env-file .env.prod --profile bundled-db up -d postgres neo4j
   ```
2. Enable `pgvector` and run migrations:
   ```bash
   docker exec aionis_postgres psql -U aionis -d aionis -c "CREATE EXTENSION IF NOT EXISTS vector;"
   docker exec -i aionis_postgres psql -U aionis -d aionis < database_setup.sql
   ```
3. Start the full stack:
   ```bash
   docker compose -f docker-compose.prod.yml --env-file .env.prod --profile bundled-db up -d
   ```

### Upgrading an Existing Deployment

Back up Postgres, then re-run `database_setup.sql` **before** starting the new server version. The script is safe to repeat. It makes agent, agent group and session type IDs unique per project, and adds a `default` agent group and session type to every project.

```bash
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f database_setup.sql
```

Check these changes before upgrading:

- API key scopes are now enforced. Keys created without `scopes` hold only `session:rw` and can no longer manage agents, sessions, keys or settings.
- Session endpoints reject requests without an API key, unless `AIONIS_ALLOW_DEFAULT_AUTH=true`.
- Messages stored before this version are found by their words only, not by meaning, because the model that embedded them was not recorded. Messages stored from now on are found both ways.
- Changing a project's OpenAI key setting changes the embedding model. Messages embedded by the earlier model are then found by their words only.
- Deleting a session now also deletes its messages and knowledge graph data. It needs the worker and Neo4j to be running.
- Deleting a user now also deletes all of the user's sessions, with their messages and knowledge graph data. This cannot be undone for the graph data.
- Deleting a session type returns 409 while active sessions use it. Delete those sessions first.
- The ID of a deleted user or session can be used again. Creating a session now needs the worker and Neo4j to be running, because it clears old graph data stored under that ID.
- New session IDs cannot start or end with spaces, or start with the project ID. The server returns 400.
- The worker now reports unhealthy, and the server does not start, when the embedding model cannot be loaded. Earlier versions stored random vectors instead. Those messages are found by their words only.
- `embedding_model` in the project settings now takes effect. It accepts `text-embedding-3-small` and `text-embedding-3-large`. If you already set the large model, messages embedded before the upgrade are found by their words only.
- An OpenAI key stored for the default project is now used.
- Search text is no longer logged. Earlier versions stored it in `agent_interaction_logs`, in the `query_params` field.
- The MCP transport name `streamable-http` is gone. It ran the SSE transport, so use `sse`.
- API keys can be bound to one agent with `agent_id`. Existing keys stay unbound and work as before.
- Message and episode quotas now also apply to `POST` and `PUT /knowledge/`. A project at its message limit gets 402 there until it deletes messages.
- Stripe events that do not change a subscription no longer change the plan. Organizations that a completed checkout moved to `free` by mistake stay there until Stripe sends the next subscription event.
- Earlier versions could leave messages behind when a session, session type or user was deleted. The server refuses to reuse such an ID and returns 409. To remove the old content of a session, call `DELETE /cluster/v1/sessions/<id>`; it deletes the content and returns 404, because the session itself is already gone. For a user, call `DELETE /cluster/v1/users/<id>` again. This read-only query lists the sessions with leftover messages:

  ```sql
  SELECT m.project_id, m.session_id, COUNT(*) AS messages
  FROM messages m
  LEFT JOIN sessions s
    ON s.project_id = m.project_id AND s.session_id = m.session_id AND s.deleted_at IS NULL
  WHERE m.deleted_at IS NULL AND s.session_id IS NULL
  GROUP BY m.project_id, m.session_id;
  ```
- Messages above 50,000 bytes and search queries above 1,000 bytes return 400.
- Request bodies above `common.http.max_request_size` (5 MB by default) return 413.

---

## 4. Verify HTTPS Endpoints

```bash
# 1. API Health
curl -fsS https://api.example.com/health

# 2. Self-Serve Signup (with AIONIS_SIGNUP_SECRET if AIONIS_OPEN_SIGNUP=false)
curl -fsS -X POST https://api.example.com/control/v1/signup \
  -H "Content-Type: application/json" \
  -H "X-Signup-Secret: $AIONIS_SIGNUP_SECRET" \
  -d '{"name":"Prod Test Org","owner_email":"ops@example.com"}'

# 3. Remote MCP Gateway Health / SSE Stream
curl -iN https://api.example.com/mcp \
  -H "Authorization: Bearer aionis_live_YOUR_KEY"
```
