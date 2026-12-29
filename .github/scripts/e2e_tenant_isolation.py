"""E2E check: projects can reuse each other's IDs without sharing data, and API key scopes are enforced."""

import os

import httpx

BASE_URL = os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080")
SCOPE = {"agent_id": "shared-agent", "user_id": "shared-user"}
MEMORIES = "/sessions/v1/shared-session/memories/"

client = httpx.Client(base_url=BASE_URL, timeout=30)


def call(key, method, path, params=None, json=None, expected=200):
    headers = {"Authorization": f"Bearer {key}"} if key else {}
    resp = client.request(method, path, params=params, json=json, headers=headers)
    assert resp.status_code == expected, f"{method} {path}: {resp.status_code} {resp.text}"
    return resp.json()


def create_session(key):
    """Create the same user, agent and session IDs in the key's project, using its default session type."""
    call(key, "POST", "/cluster/v1/users/", json={"user_id": "shared-user", "name": "CI"}, expected=201)
    call(key, "POST", "/cluster/v1/agents/",
         json={"agent_id": "shared-agent", "name": "CI", "permission": "crud"}, expected=201)
    call(key, "PUT", "/cluster/v1/agent-groups/default",
         json={"variable": "agent_ids", "value": ["shared-agent"]})
    call(key, "POST", "/cluster/v1/sessions/", expected=201,
         json={"session_id": "shared-session", "user_id": "shared-user", "session_type_id": "default"})


def contents(key):
    return [m["content"] for m in call(key, "GET", MEMORIES, {**SCOPE, "last_n": 10})["messages"]]


call(None, "POST", "/control/v1/signup", json={"name": "Paid", "plan_tier": "enterprise"}, expected=400)
first, second = (call(None, "POST", "/control/v1/signup", json={"name": name}, expected=201)["api_key"]
                 for name in ("Tenant One", "Tenant Two"))
default_project = call(os.environ["AIONIS_CLUSTER_API_KEY"], "POST", "/control/v1/api-keys", expected=201,
                       json={"name": "CI", "scopes": ["session:rw", "cluster:admin"]})["api_key"]

for key, word in ((first, "Tanganyika"), (second, "Titicaca"), (default_project, "Baikal")):
    create_session(key)
    call(key, "POST", MEMORIES, SCOPE, {"messages": [{"role": "user", "role_type": "user", "content": word}]}, 201)

assert contents(first) == ["Tanganyika"]
assert contents(second) == ["Titicaca"]
assert contents(default_project) == ["Baikal"]
for key, foreign in ((first, "Titicaca"), (second, "Tanganyika")):
    found = call(key, "GET", MEMORIES + "search", {**SCOPE, "query": foreign})
    assert all(foreign not in m["content"] for m in found["messages"] or []), found

session_only = call(first, "POST", "/control/v1/api-keys", json={"name": "agent"}, expected=201)["api_key"]
assert contents(session_only) == ["Tanganyika"]
call(session_only, "GET", "/cluster/v1/agents/", expected=403)
call(session_only, "POST", "/control/v1/api-keys", json={"name": "more"}, expected=403)
call(None, "GET", MEMORIES, SCOPE, expected=401)

# A key bound to one agent cannot act as another agent, and an admin key cannot be bound.
call(first, "POST", "/cluster/v1/agents/", json={"agent_id": "other-agent", "name": "CI", "permission": "crud"}, expected=201)
call(first, "PUT", "/cluster/v1/agent-groups/default",
     json={"variable": "agent_ids", "value": ["shared-agent", "other-agent"]})
bound = call(first, "POST", "/control/v1/api-keys", json={"name": "bound", "agent_id": SCOPE["agent_id"]}, expected=201)["api_key"]
assert contents(bound) == ["Tanganyika"]
call(bound, "GET", MEMORIES, {**SCOPE, "agent_id": "other-agent"}, expected=403)
call(session_only, "GET", MEMORIES, {**SCOPE, "agent_id": "other-agent"})
call(first, "POST", "/control/v1/api-keys", expected=400,
     json={"name": "bound admin", "agent_id": SCOPE["agent_id"], "scopes": ["cluster:admin"]})
print("Tenant isolation and scope E2E checks passed")
