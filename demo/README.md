# Aionis Multi-Agent Demo

A demonstration of Agent-to-Agent (A2A) collaboration over shared memory and knowledge graphs using **Aionis**.

## Prerequisites

* A running Aionis API server. See [Quickstart](../README.md) in the main README.
* Python 3.11+
* Access to the Claude API. The interactive demo sends your input to Claude, and each request costs a few Claude calls.

## Quick Start

Run these commands in the `demo` directory.

1. **Install dependencies:**
   ```bash
   pip install -r requirements.txt
   ```

2. **Create a project and use its API key:**
   ```bash
   curl -X POST http://localhost:8080/control/v1/signup \
     -H "Content-Type: application/json" \
     -d '{"name":"Demo"}'
   export AIONIS_API_KEY=aionis_live_...   # "api_key" from the response, shown only once
   ```
   If the server has signup closed, also send the `X-Signup-Secret` header. An existing project key works too, if it has the `session:rw` and `cluster:admin` scopes.

3. **Register the demo user and agents:**
   ```bash
   python simple_demo.py
   ```

4. **Set up Claude access:**
   ```bash
   ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
   ```

5. **Run the interactive multi-agent demo:**
   ```bash
   python run_demo.py
   ```

## Demo Scenarios

* **Internal A2A (`contract-parser` → `risk-assessor`):** The parser stores its contract analysis in the session. The risk assessor finds it with a session search and adds its own assessment.
* **External A2A (`portfolio-analyzer` → `market-data-external`):** A read-only guest agent runs as a separate process and reads the session. Its quotes and news are made up; do not use them for real decisions. The guest process receives the same project API key as the demo.

## Configuration

| Variable | Default | Description |
| :--- | :--- | :--- |
| `AIONIS_API_KEY` | none | Project API key (required) |
| `AIONIS_BASE_URL` | `http://localhost:8080` | Aionis server |
| `DEMO_CLAUDE_MODEL` | `claude-opus-5-6` | Claude model. The default needs an organization with 30-day data retention. Another model must support `effort` and server-side `fallbacks`, so Haiku models do not work |
| `DEMO_VERBOSE` | `true` | Print each agent's decisions and Aionis calls |

## Files

* `simple_demo.py` — Registers the demo user and agents.
* `aionis_admin.py` — Setup calls: user, agents, agent group and sessions.
* `run_demo.py` — Interactive multi-agent CLI orchestrator.
* `config/agent_configs.py` — Agent system prompts and roles.
* `config/api_config.py` — Server, API key and Claude settings.

## Session API Endpoints Used by Agents

```text
1. ADD MEMORY:       POST   /sessions/v1/{session_id}/memories/?agent_id={agent_id}&user_id={user_id}
2. GET MEMORIES:     GET    /sessions/v1/{session_id}/memories/?agent_id={agent_id}&user_id={user_id}&last_n=10
3. SEARCH MEMORIES:  GET    /sessions/v1/{session_id}/memories/search?agent_id={agent_id}&user_id={user_id}&query={query}
4. SEARCH KNOWLEDGE: GET    /sessions/v1/{session_id}/knowledge/?agent_id={agent_id}&user_id={user_id}&query={query}
```

`GET MEMORIES` returns only the messages of the given agent. The two searches cover every agent in the session.
