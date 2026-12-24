"""E2E check: deletes and updates reach both PostgreSQL and the Neo4j knowledge graph."""

from concurrent.futures import ThreadPoolExecutor
import os

import httpx

SESSION = "/sessions/v1/ci-session"
SCOPE = {"agent_id": "ci-agent", "user_id": "ci-user"}

client = httpx.Client(
    base_url=os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080"),
    headers={"Authorization": f"Bearer {os.environ['AIONIS_API_KEY']}"},
    timeout=30,
)


def call(method, path, params=None, json=None, expected=200):
    resp = client.request(method, path, params=params, json=json)
    assert resp.status_code == expected, f"{method} {path}: {resp.status_code} {resp.text}"
    return resp.json()


def session(method, path, json=None, expected=200, **params):
    return call(method, SESSION + path, {**SCOPE, **params}, json, expected)


def found_text(query):
    """Return the text of every message and fact that a search finds. Related messages may match too."""
    result = session("GET", "/memories/search", query=query)
    return " ".join(item["content"] for item in result["messages"] + result["facts"])


def assert_state(stored, searchable, not_searchable):
    messages = session("GET", "/memories/", last_n=50)["messages"]
    assert sorted(m["content"] for m in messages) == sorted(stored), messages
    for word in searchable:
        assert word in found_text(word), f"{word} not searchable"
    for word in not_searchable:
        assert word not in found_text(word), f"{word} still searchable"
    return messages


def user_messages(*contents):
    return {"messages": [{"role": "user", "role_type": "user", "content": c} for c in contents]}


call("POST", "/cluster/v1/users/", json={"user_id": "ci-user", "name": "CI"}, expected=201)
call("POST", "/cluster/v1/agents/", json={"agent_id": "ci-agent", "name": "CI", "permission": "crud"}, expected=201)
call("POST", "/cluster/v1/session-types/", json={"session_type_id": "ci-type", "name": "CI"}, expected=201)
call("POST", "/cluster/v1/sessions/",
     json={"session_id": "ci-session", "user_id": "ci-user", "session_type_id": "ci-type"}, expected=201)

# Both messages share one graph episode, so a selective delete must rebuild the survivor.
session("POST", "/memories/", user_messages("Zanzibar", "Kilimanjaro"), expected=201)
stored = assert_state(["Zanzibar", "Kilimanjaro"], ["Zanzibar", "Kilimanjaro"], [])

target = next(m["uuid"] for m in stored if m["content"] == "Zanzibar")
session("DELETE", "/memories/", {"message_uuids": []}, expected=400)
assert session("DELETE", "/memories/", {"message_uuids": [target]})["deleted_count"] == 1
assert_state(["Kilimanjaro"], ["Kilimanjaro"], ["Zanzibar"])

session("PUT", "/knowledge/", user_messages("Serengeti"))
assert_state(["Serengeti"], ["Serengeti"], ["Kilimanjaro"])

assert session("DELETE", "/memories/")["deleted_count"] == 1
assert_state([], [], ["Serengeti"])

session("POST", "/knowledge/", user_messages("Okavango"), expected=201)
assert session("DELETE", "/knowledge/")["deleted_count"] == 1
assert_state([], [], ["Okavango"])
# Parallel deletes from one episode must not restore each other's text.
# Keep the script well under the free plan's 60 requests per minute.
for first, second, kept in (("Amazon", "Volga", "Mekong"), ("Yukon", "Zambezi", "Orinoco")):
    session("POST", "/memories/", user_messages(first, second, kept), expected=201)
    uuids = {m["content"]: m["uuid"] for m in session("GET", "/memories/", last_n=50)["messages"]}
    with ThreadPoolExecutor(max_workers=2) as pool:
        deletes = [pool.submit(session, "DELETE", "/memories/", {"message_uuids": [uuids[word]]})
                   for word in (first, second)]
        assert [d.result()["deleted_count"] for d in deletes] == [1, 1]
    assert_state([kept], [kept], [first, second])
    session("DELETE", "/memories/")

worker_url = os.getenv("AIONIS_WORKER_URL", "http://127.0.0.1:8091")
for path in ("/embed", "/knowledge/search", "/knowledge/delete-messages"):
    status = httpx.post(worker_url + path, json={}, timeout=10).status_code
    assert status == 401, f"unauthenticated worker call to {path}: {status}"
print("Delete and update E2E checks passed")
