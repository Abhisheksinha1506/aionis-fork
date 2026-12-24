# Aionis Live Multi-Agent Collaboration

**Aionis** enables multiple AI agents—both internal specialists and external guest agents—to share session memory and temporal knowledge graphs safely within an isolated `project_id`.

## Collaboration Topologies

### 1. Sequential Agency
```text
Agent A ──► Session Memory + Graph (<project_id>:<session_id>) ──► Agent B ──► Agent C
```
Each agent reads and appends to the same session-scoped memory and Neo4j knowledge graph, preserving temporal validity (`ValidAt`, `InvalidAt`) across handoffs.

### 2. Concurrent Agency with Role-Based Access
* **Agents (`/cluster/v1/agents/`):** Registered with explicit CRUD permissions (`c`, `r`, `u`, `d`) and a `guest` flag.
* **Agent Groups (`/cluster/v1/agent-groups/`):** Group agents by capability (e.g., `legal-team`, `external-auditors`).
* **Session Types (`/cluster/v1/session-types/`):** Bind allowed `agent_group_ids` to a session template. `AccessControlMiddleware` verifies group membership and HTTP method permissions on every `/sessions/v1/:sessionId/*` request.

### 3. External Guest Agents via Remote MCP
External agents connect to the **Aionis MCP Gateway** (`https://api.example.com/mcp` or `http://localhost:8092/sse`) using a scoped `aionis_live_...` API key. Replace `api.example.com` with your own domain:

```json
{
  "mcpServers": {
    "aionis": {
      "url": "https://api.example.com/mcp",
      "headers": {
        "Authorization": "Bearer aionis_live_YOUR_KEY"
      }
    }
  }
}
```

The gateway forwards the `Authorization` header to `cmd/aionis-server`, enforcing the project's tenant boundary, agent permissions, and rate/quota limits.
