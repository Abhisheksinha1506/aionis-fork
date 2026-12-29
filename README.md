<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/aionis-logo-cream.png">
    <img src="assets/aionis-logo-navy.png" alt="Aionis logo: two hands reaching for the same point" width="240">
  </picture>
</p>

<h1 align="center">Aionis</h1>

<p align="center"><strong>Shared memory for AI agents.</strong><br>
One agent stores what it learns. Every agent in the session can find it.</p>

<p align="center">
  <a href="https://github.com/Abhisheksinha1506/aionis-fork/actions/workflows/ci.yml"><img src="https://github.com/Abhisheksinha1506/aionis-fork/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI status"></a>
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go 1.26">
  <img src="https://img.shields.io/badge/Python-3.11%2B-3776AB?logo=python&logoColor=white" alt="Python 3.11 or later">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL_v3-blue.svg" alt="License: AGPL v3"></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#connect-your-agents">Connect your agents</a> ·
  <a href="#api-reference">API</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="docs/DEPLOYMENT.md">Deploy</a>
</p>

---

Aionis is a self-hosted server that stores conversation memory for your agents. It adds a knowledge graph built from the messages, and checks on every call what each agent may do. Use it over HTTP, from Python or TypeScript, or through MCP.

## Features

| Feature | What it does |
| :--- | :--- |
| **Search by meaning** | Finds messages by words or by meaning, across every agent in a session. |
| **Knowledge graph** | Finds names and other entities in messages with fixed rules, stores them in Neo4j, and returns the sentences about them as facts. Search does not follow relationships between entities. |
| **Agent permissions** | Each agent has create, read, update and delete rights. Groups decide which sessions it can join. |
| **Separate tenants** | Every project has its own data, API keys, rate limits and quotas. |
| **MCP gateway** | Gives MCP clients eight memory and knowledge tools. |
| **Your choice of embeddings** | Runs a local model by default. A project can use its own OpenAI key, stored encrypted. |

## How it works

```mermaid
flowchart TB
    A[Agents and SDKs] -->|HTTP| S
    M[MCP clients] -->|SSE| G[MCP gateway<br/>:8092]
    G -->|HTTP| S[API server, Go<br/>:8080]
    S --> P[(PostgreSQL + pgvector<br/>messages, embeddings, tenants)]
    S --> W[Worker, Python<br/>:8091]
    W --> N[(Neo4j<br/>knowledge graph)]
```

Four terms are enough to get started:

- **Session**: one shared memory space, owned by one user.
- **Agent**: a caller with its own permissions, such as `crud` or `r`.
- **Agent group**: a list of agents.
- **Session type**: decides which agent groups can use a session.

Each new project starts with a `default` agent group and a `default` session type.

## Quick start

You need Docker with Compose, and `curl`.

### 1. Start Aionis

```bash
git clone https://github.com/Abhisheksinha1506/aionis-fork.git aionis
cd aionis

# Databases first, then the schema, then everything else
docker compose up -d --wait postgres neo4j
docker exec aionis_postgres psql -U aionis -d aionis -c "CREATE EXTENSION IF NOT EXISTS vector;"
docker exec -i aionis_postgres psql -U aionis -d aionis < database_setup.sql
docker compose up -d

curl http://localhost:8080/health
```

> [!WARNING]
> This setup is for local development. It uses default passwords and allows some calls without an API key. For a real server, follow the [deployment guide](docs/DEPLOYMENT.md).

### 2. Create a project

```bash
curl -X POST http://localhost:8080/control/v1/signup \
  -H "Content-Type: application/json" \
  -d '{"name":"Acme AI"}'
```

Copy `api_key` from the response. It is shown only once.

```bash
export AIONIS_API_KEY=aionis_live_...
```

### 3. Add a user, two agents and a session

```bash
api() {
  curl -sS -X "$1" "http://localhost:8080$2" \
    -H "Authorization: Bearer $AIONIS_API_KEY" \
    -H "Content-Type: application/json" -d "$3"
  echo
}

api POST /cluster/v1/users/    '{"user_id":"user-1","name":"Sam"}'
api POST /cluster/v1/agents/   '{"agent_id":"researcher","name":"Researcher","permission":"crud"}'
api POST /cluster/v1/agents/   '{"agent_id":"writer","name":"Writer","permission":"r"}'
api PUT  /cluster/v1/agent-groups/default '{"variable":"agent_ids","value":["researcher","writer"]}'
api POST /cluster/v1/sessions/ '{"session_id":"session-1","user_id":"user-1","session_type_id":"default"}'
```

### 4. Store with one agent, search with another

```bash
api POST "/sessions/v1/session-1/memories/?agent_id=researcher&user_id=user-1" \
  '{"messages":[{"role":"user","role_type":"user","content":"Alice manages the Acme account."}]}'

curl -sS -G http://localhost:8080/sessions/v1/session-1/memories/search \
  -H "Authorization: Bearer $AIONIS_API_KEY" \
  -d agent_id=writer -d user_id=user-1 --data-urlencode "query=Acme account"
```

The writer finds the message that the researcher stored.

**Next:** run the [multi-agent demo](demo/README.md), or open the console at <http://localhost:8080/console/>.

## Connect your agents

### Python

```bash
pip install ./sdks/python
```

```python
from aionis import AionisClient

client = AionisClient(
    api_key="aionis_live_YOUR_KEY",
    base_url="http://localhost:8080",
    agent_id="researcher",
    user_id="user-1",
)
client.add_memory("session-1", [{"role": "user", "content": "Acme signed a Q4 contract."}])
print(client.search_memory("session-1", "Acme contract"))
```

`AsyncAionisClient` has the same methods for async code.

### TypeScript

Build the package, then install it in your project by path:

```bash
cd sdks/typescript && npm ci && npm run build
```

```ts
import { Aionis } from "aionis-client";

const aionis = new Aionis({
  apiKey: "aionis_live_YOUR_KEY",
  baseUrl: "http://localhost:8080",
  agentId: "researcher",
  userId: "user-1",
});
await aionis.addMemory("session-1", [{ role: "user", content: "Acme signed a Q4 contract." }]);
console.log(await aionis.searchMemory("session-1", "Acme contract"));
```

> [!IMPORTANT]
> Install both SDKs from this repository. They are not on npm or PyPI yet, and the `aionis` and `@aionis/sdk` packages on npm belong to other projects. Both need the base URL of your own server.

### MCP

The gateway runs on port 8092 and passes each caller's own API key to the server. It uses the SSE transport.

```json
{
  "mcpServers": {
    "aionis": {
      "url": "http://localhost:8092/sse",
      "headers": { "Authorization": "Bearer aionis_live_YOUR_KEY" }
    }
  }
}
```

<details>
<summary>Run the MCP server locally over <code>stdio</code> instead</summary>

Install `internal/mcp/requirements.txt` first. The client must start the command in the repository folder.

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

</details>

| Memory tools | Knowledge tools |
| :--- | :--- |
| `get_memory` | `search_knowledge` |
| `add_memory` | `create_knowledge` |
| `search_memory` | `update_knowledge` |
| `delete_memory` | `delete_knowledge` |

## API reference

Send `Authorization: Bearer <key>` with every request, except health checks, signup and billing webhooks.

### Memory and knowledge

These paths start with `/sessions/v1/:sessionId`. They need `agent_id` and `user_id` as query parameters.

| Method | Path | What it does |
| :--- | :--- | :--- |
| `GET` | `/memories/` | Lists the agent's own messages. `last_n` sets how many (default 10) |
| `POST` | `/memories/` | Stores 1 to 30 messages of at most 50,000 bytes each |
| `GET` | `/memories/search` | Searches the messages of every agent in the session |
| `DELETE` | `/memories/` | Deletes the agent's messages and the graph data built from them |
| `GET` | `/knowledge/` | Same search as `/memories/search`. Takes `query` |
| `POST` | `/knowledge/` | Stores messages, with the same limits |
| `PUT` | `/knowledge/` | Replaces the agent's messages in the session |
| `DELETE` | `/knowledge/` | Deletes the agent's messages in the session |

<details>
<summary><strong>Search and delete options</strong></summary>

**Search**

- `query` (or `q` on `/memories/search`): at most 1,000 bytes.
- `limit`: at most 100.
- `min_score`: from 0 to 1. Values below 0.3 count as 0.3.
- A message matches if it contains all the words, or if its meaning is close enough.
- `facts` in the response holds matching knowledge graph entries.

**Delete memories**

- Without a body, it deletes all of the agent's messages in the session.
- With `{"message_uuids":["..."]}`, it deletes only those messages.
- The response includes `deleted_count`.

</details>

### Project and keys

| Method | Path | What it does |
| :--- | :--- | :--- |
| `POST` | `/control/v1/signup` | Creates an organization, a project and its first API key |
| `GET` | `/control/v1/usage` | Shows the plan, usage and remaining quota |
| `POST` | `/control/v1/api-keys` | Creates another key. The default scope is `session:rw` |
| `DELETE` | `/control/v1/api-keys/:keyId` | Revokes a key |
| `GET` `PUT` | `/control/v1/project/settings` | Reads or sets the project's OpenAI key and embedding model |
| `GET` | `/control/v1/billing` | Shows the plan and billing status |

Users, agents, agent groups, session types, sessions and monitoring are under `/cluster/v1/`.

- Deleting a session or a user also deletes the stored messages and graph data. For a user, this covers all of the user's sessions.
- A session type that active sessions still use cannot be deleted. The server returns `409`.
- The ID of a deleted user or session can be used again.

### Key scopes

| Scope | Allows |
| :--- | :--- |
| `session:rw` | `/sessions/v1/*` and `GET /control/v1/usage` |
| `cluster:admin` | `/cluster/v1/*`, `/control/v1/*` and `/console/api/*` |

The signup key has both scopes. Give agents a key with only `session:rw`.

A `session:rw` key can act as any agent in its project, because the request names the agent. To limit a key to one agent, add `agent_id` when you create it. Other agents then get `403`. A key with `agent_id` cannot have `cluster:admin`.

```bash
api POST /control/v1/api-keys '{"name":"researcher key","agent_id":"researcher"}'
```

<details>
<summary><strong>Single-tenant servers: use the cluster key</strong></summary>

`AIONIS_CLUSTER_API_KEY` manages the default project but cannot call session endpoints. Use it to create a key for your agents:

```bash
curl -X POST http://localhost:8080/control/v1/api-keys \
  -H "Authorization: Bearer $AIONIS_CLUSTER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"agents","scopes":["session:rw"]}'
```

</details>

### Plans and billing

| Plan | Stored messages | Episodes per month | Requests per minute |
| :--- | ---: | ---: | ---: |
| `free` | 10,000 | 2,500 | 60 |
| `pro` | 250,000 | 50,000 | 600 |
| `enterprise` | Unlimited | Unlimited | Unlimited |

New organizations start on `free`. Only verified billing webhooks change the plan. The default project of a self-hosted server has no limits. Over the rate limit, the server returns `429`; over a quota, `402`.

Both quotas apply to every write to `/memories/` and `/knowledge/`, including `PUT /knowledge/`. A project that has reached its stored message limit must delete messages before it can write again.

| Provider | Webhook | Signature header |
| :--- | :--- | :--- |
| Stripe | `POST /billing/v1/webhooks/stripe` | `Stripe-Signature` |
| Razorpay | `POST /billing/v1/webhooks/razorpay` | `X-Razorpay-Signature` |

For Stripe, these events change the plan: `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, and `checkout.session.completed` when the checkout is paid. Set `org_id` and optionally `plan_tier` in the metadata of both the checkout session and the subscription. The server acknowledges other events and ignores them.

## Configuration

Set these as environment variables, or use a YAML file based on [aionis.yaml.example](aionis.yaml.example).

**Set these on every real server**

| Variable | Default | Description |
| :--- | :--- | :--- |
| `AIONIS_CLUSTER_API_KEY` | Development key | Admin key. The server refuses to start with the default |
| `AIONIS_WORKER_SECRET` | None | Secret shared by the server and the worker. Neither starts without it |
| `AIONIS_ENCRYPTION_KEY` | None | Encrypts stored OpenAI keys. Changing it makes stored keys unreadable |
| `AIONIS_SIGNUP_SECRET` | None | When set, signup needs it in the `X-Signup-Secret` header |
| `AIONIS_OPEN_SIGNUP` | `true` | Set to `false` to close signup when there is no signup secret |

<details>
<summary><strong>Databases, ports, billing and development settings</strong></summary>

| Variable | Default | Description |
| :--- | :--- | :--- |
| `AIONIS_HTTP_PORT` | `8080` | API server port |
| `AIONIS_CORS_ALLOW_ORIGINS` | See the example file | Origins that browser clients may use |
| `AIONIS_DB_HOST` / `AIONIS_DB_PORT` | `localhost` / `5432` | PostgreSQL address |
| `AIONIS_DB_USER` / `AIONIS_DB_PASSWORD` / `AIONIS_DB_NAME` | `aionis` / `aionis_pass` / `aionis` | PostgreSQL login |
| `AIONIS_DB_SSLMODE` | `disable` | `require` encrypts the connection. `verify-full` also checks the server's identity. Managed databases such as Neon need one of these |
| `AIONIS_NEO4J_URI` | `bolt://localhost:7687` | Neo4j address |
| `AIONIS_NEO4J_USERNAME` / `AIONIS_NEO4J_PASSWORD` | `neo4j` / `password` | Neo4j login |
| `AIONIS_WORKER_URL` | `http://127.0.0.1:8091` | Worker address |
| `AIONIS_STRIPE_WEBHOOK_SECRET` | None | Checks Stripe webhooks |
| `AIONIS_RAZORPAY_WEBHOOK_SECRET` | None | Checks Razorpay webhooks |
| `AIONIS_API_KEY` | None | Key for the local `stdio` MCP server. The gateway ignores it |
| `AIONIS_ALLOW_MOCK_EMBEDDINGS` | `false` | Tests only. Lets the worker run without an embedding model. Search by meaning then returns random matches |
| `AIONIS_ALLOW_DEFAULT_AUTH` | `false` | Local development only. Allows the default cluster key, no worker secret, and session calls without a key |

</details>

## Develop

Run the databases in Docker, and the worker and server on your machine. You need Go 1.26+ and Python 3.11+.

```bash
# Databases and schema
docker compose up -d --wait postgres neo4j
docker exec aionis_postgres psql -U aionis -d aionis -c "CREATE EXTENSION IF NOT EXISTS vector;"
docker exec -i aionis_postgres psql -U aionis -d aionis < database_setup.sql

# Worker
python3 -m venv .venv && source .venv/bin/activate
pip install -r requirements.txt
AIONIS_ALLOW_DEFAULT_AUTH=true python -m uvicorn internal.knowledge.python.worker_server:app --host 127.0.0.1 --port 8091
```

```bash
# Server, in a second terminal
AIONIS_ALLOW_DEFAULT_AUTH=true go run ./cmd/aionis-server
```

| Folder | Contents |
| :--- | :--- |
| `cmd/`, `internal/` | Go API server |
| `internal/knowledge/python/` | Python worker: embeddings and the knowledge graph |
| `internal/mcp/` | MCP server and gateway |
| `sdks/` | Python and TypeScript clients |
| `demo/` | Multi-agent demo with Claude |
| `docs/` | Deployment and multi-agent guides |

## Learn more

- [Deployment guide](docs/DEPLOYMENT.md): put Aionis on a server with HTTPS.
- [Multi-agent patterns](docs/LIVE_AGENCY.md): sequential, concurrent and guest agents.
- [Contributing](CONTRIBUTING.md): setup and the checks a pull request must pass.
- [Security policy](SECURITY.md): report a vulnerability privately.

## License

Aionis is licensed under the [GNU Affero General Public License](LICENSE), version 3 only (`AGPL-3.0-only`).
