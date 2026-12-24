"""E2E check: search returns stored messages and graph facts, and deleting a session removes its content."""

import os

import httpx

WORKER_URL = os.getenv("AIONIS_WORKER_URL", "http://127.0.0.1:8091")
WORKER_AUTH = {"Authorization": f"Bearer {os.environ['AIONIS_WORKER_SECRET']}"}
SESSION = "/sessions/v1/search-session"

client = httpx.Client(base_url=os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080"), timeout=30)


def call(method, path, expected=200, **kwargs):
    resp = client.request(method, path, **kwargs)
    assert resp.status_code == expected, f"{method} {path}: {resp.status_code} {resp.text}"
    return resp.json()


def scope(agent):
    return {"agent_id": agent, "user_id": "search-user"}


def search(query, **params):
    return call("GET", SESSION + "/memories/search", params={**scope("reader"), "query": query, **params})


def episodes():
    group = f"{account['project']['id']}:search-session"
    resp = httpx.post(WORKER_URL + "/knowledge/episodes", json={"group_ids": [group]}, headers=WORKER_AUTH, timeout=10)
    resp.raise_for_status()
    return resp.json()["count"]


account = call("POST", "/control/v1/signup", 201, json={"name": "Search"})
client.headers["Authorization"] = f"Bearer {account['api_key']}"
call("POST", "/cluster/v1/users/", 201, json={"user_id": "search-user", "name": "CI"})
for agent in ("writer", "reader"):
    call("POST", "/cluster/v1/agents/", 201, json={"agent_id": agent, "name": agent, "permission": "crud"})
call("PUT", "/cluster/v1/agent-groups/default", json={"variable": "agent_ids", "value": ["writer", "reader"]})
types = call("GET", "/cluster/v1/session-types/", params={"agent_group_id": "default"})
assert "default" in str(types), types
call("POST", "/cluster/v1/sessions/", 201,
     json={"session_id": "search-session", "user_id": "search-user", "session_type_id": "default"})

for content in ("Alice manages Bob.", "Lunch is at noon"):
    call("POST", SESSION + "/memories/", 201, params=scope("writer"),
         json={"messages": [{"role": "user", "role_type": "user", "content": content}]})
stored = call("GET", SESSION + "/memories/", params={**scope("writer"), "last_n": 10})["messages"]
alice = next(m for m in stored if m["content"].startswith("Alice"))

# Another agent of the session finds the stored message itself. The full text also matches by embedding.
found = search("alice manages bob")
assert [m["uuid"] for m in found["messages"]] == [alice["uuid"]], found
assert {f["metadata"]["entity"] for f in found["facts"]} == {"Alice", "Bob"}, found
exact = search("Alice manages Bob.", min_score=0.99)["messages"]
assert exact[0]["score"] > 0.99, exact
assert search("zebra")["total_count"] == 0
call("GET", SESSION + "/memories/search", 400, params={**scope("reader"), "query": "x", "min_score": 2})

assert episodes() == 2
call("DELETE", "/cluster/v1/sessions/search-session")
assert episodes() == 0
print("Search and session delete E2E checks passed")
