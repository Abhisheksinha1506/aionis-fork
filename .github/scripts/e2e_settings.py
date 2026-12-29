"""E2E check: project settings, session type groups and logs keep the values that were sent, but no search text.

Runs psql, so set the PGHOST, PGUSER, PGPASSWORD and PGDATABASE variables to the server's database.
"""

import os
import subprocess
import time

import httpx

client = httpx.Client(base_url=os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080"), timeout=30)


def call(method, path, expected=200, **kwargs):
    resp = client.request(method, path, **kwargs)
    assert resp.status_code == expected, f"{method} {path}: {resp.status_code} {resp.text}"
    return resp.json()


account = call("POST", "/control/v1/signup", 201, json={"name": "Settings"})
client.headers["Authorization"] = f"Bearer {account['api_key']}"

# Agent groups of a session type can be changed, and they decide which agents get in.
scope = {"agent_id": "set-agent", "user_id": "set-user"}
call("POST", "/cluster/v1/agents/", 201, json={"agent_id": "set-agent", "name": "CI", "permission": "crud"})
call("POST", "/cluster/v1/agent-groups/", 201, json={"agent_group_id": "set-group", "name": "CI", "agent_ids": ["set-agent"]})
call("POST", "/cluster/v1/users/", 201, json={"user_id": "set-user"})
call("POST", "/cluster/v1/sessions/", 201,
     json={"session_id": "set-session", "user_id": "set-user", "session_type_id": "default"})
call("GET", "/sessions/v1/set-session/memories/", 403, params=scope)
updated = call("PUT", "/cluster/v1/session-types/default", json={"variable": "agent_groups", "value": ["set-group"]})
assert updated["agent_groups"] == ["set-group"], updated
call("GET", "/sessions/v1/set-session/memories/", params=scope)

# Search text is not written to the interaction log.
call("GET", "/sessions/v1/set-session/memories/search", params={**scope, "query": "Popocatepetl"})
logged = f"""SELECT request_data->>'query_params' FROM agent_interaction_logs
             WHERE project_id = '{account['project']['id']}' AND endpoint LIKE '%/search'"""
for _ in range(20):  # The log is written in the background.
    rows = subprocess.run(["psql", "-qAt", "-c", logged], check=True, capture_output=True, text=True).stdout.strip()
    if rows:
        break
    time.sleep(0.25)
assert "agent_id=set-agent" in rows and "Popocatepetl" not in rows, rows

# A change of one setting keeps the other. This comes last, because writes would now call OpenAI.
settings = "/control/v1/project/settings"
call("PUT", settings, 400, json={"embedding_model": "text-embedding-ada-002"})
call("PUT", settings, json={"openai_api_key": "sk-ci-test"})
saved = call("PUT", settings, json={"embedding_model": "text-embedding-3-large"})
assert (saved["has_openai_key"], saved["embedding_model"]) == (True, "text-embedding-3-large"), saved
print("Settings and logging E2E checks passed")
