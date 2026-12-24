# Aionis Multi-Agent Demo

A demonstration of Agent-to-Agent (A2A) collaboration over shared memory and knowledge graphs using **Aionis**.

## Prerequisites

* An Aionis API server running at `http://localhost:8080` (or set `AIONIS_BASE_URL`)
* Python 3.11+

## Quick Start

1. **Install dependencies:**
   ```bash
   pip install -r requirements.txt
   ```
   The scripts also import the `aionisdb` package, which this repository does not contain. They do not run without it.

2. **Register agents and run the quick check:**
   ```bash
   python simple_demo.py
   ```

3. **Run the interactive multi-agent demo:**
   ```bash
   python run_demo.py
   ```

## Demo Scenarios

* **Internal A2A (`contract-parser` ↔ `risk-assessor`):** Shows multiple internal agents sharing session-scoped memory and extracted entities within the same Aionis project.
* **External A2A (`contract-parser` ↔ `market-data-external`):** Demonstrates controlled external guest-agent access via MCP.

## Configuration

Override the target server via environment variable:

```bash
export AIONIS_BASE_URL="http://localhost:8080"
python simple_demo.py
```

## Files

* `simple_demo.py` — Registers demo agents, users, and sessions.
* `run_demo.py` — Interactive multi-agent CLI orchestrator.
* `config/agent_configs.py` — Agent system prompts and roles.
* `config/api_config.py` — Server base URL and cluster/project API key settings.

## Session API Endpoints Used by Agents

```text
1. ADD MEMORY:       POST   /sessions/v1/{session_id}/memories/?agent_id={agent_id}&user_id={user_id}
2. GET MEMORIES:     GET    /sessions/v1/{session_id}/memories/?agent_id={agent_id}&user_id={user_id}&last_n=10
3. SEARCH MEMORIES:  GET    /sessions/v1/{session_id}/memories/search?agent_id={agent_id}&user_id={user_id}&q={query}
4. SEARCH KNOWLEDGE: GET    /sessions/v1/{session_id}/knowledge/?agent_id={agent_id}&user_id={user_id}&query={query}
```
