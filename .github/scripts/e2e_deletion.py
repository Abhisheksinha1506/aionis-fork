"""E2E check: deleting users and session types leaves no readable content, and deleted IDs can be reused.

Runs psql, so set the PGHOST, PGUSER, PGPASSWORD and PGDATABASE variables to the server's database.
"""

import os
import subprocess

import httpx

SCOPE = {"agent_id": "del-agent", "user_id": "del-user"}

client = httpx.Client(base_url=os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080"), timeout=30)


def call(method, path, expected=200, **kwargs):
    resp = client.request(method, path, **kwargs)
    assert resp.status_code == expected, f"{method} {path}: {resp.status_code} {resp.text}"
    return resp.json()


def create_user(expected=201):
    call("POST", "/cluster/v1/users/", expected, json={"user_id": "del-user", "name": "CI"})


def create_session(expected=201):
    call("POST", "/cluster/v1/sessions/", expected,
         json={"session_id": "del-session", "user_id": "del-user", "session_type_id": "del-type"})


def create_type():
    call("POST", "/cluster/v1/session-types/", 201, json={"session_type_id": "del-type", "name": "CI"})


def store(content):
    call("POST", "/sessions/v1/del-session/memories/", 201, params=SCOPE,
         json={"messages": [{"role": "user", "role_type": "user", "content": content}]})


def assert_empty(word):
    """Fail if the session still returns a message or fact that contains word."""
    messages = call("GET", "/sessions/v1/del-session/memories/", params=SCOPE)["messages"]
    assert messages == [], messages
    found = call("GET", "/sessions/v1/del-session/memories/search", params={**SCOPE, "query": word})
    assert word not in str(found), found


def run_sql(statement):
    subprocess.run(["psql", "-q", "-v", "ON_ERROR_STOP=1", "-c", statement], check=True)


account = call("POST", "/control/v1/signup", 201, json={"name": "Deletion"})
client.headers["Authorization"] = f"Bearer {account['api_key']}"
call("POST", "/cluster/v1/agents/", 201, json={"agent_id": "del-agent", "name": "CI", "permission": "crud"})
create_type()
create_user()
create_user(expected=409)
create_session()
create_session(expected=409)
store("Zanzibar")

# IDs that would share the graph data of another session are rejected.
for alias in (" del-session", f"{account['project']['id']}:del-session"):
    call("POST", "/cluster/v1/sessions/", 400,
         json={"session_id": alias, "user_id": "del-user", "session_type_id": "del-type"})

# A session type in use is kept, with its sessions and their content.
call("DELETE", "/cluster/v1/session-types/del-type", 409)
assert len(call("GET", "/sessions/v1/del-session/memories/", params=SCOPE)["messages"]) == 1

# Deleting the session frees the type and the session ID, and removes the content.
call("DELETE", "/cluster/v1/sessions/del-session")
create_session()
assert_empty("Zanzibar")

call("DELETE", "/cluster/v1/sessions/del-session")
call("DELETE", "/cluster/v1/session-types/del-type")
call("DELETE", "/cluster/v1/session-types/del-type", 404)
create_type()
create_session()
assert_empty("Zanzibar")

# Deleting a user removes the user's sessions and their content, and frees the user ID.
store("Kilimanjaro")
call("DELETE", "/cluster/v1/users/del-user")
call("GET", "/sessions/v1/del-session/memories/", 403, params=SCOPE)
create_user()
create_session()
assert_empty("Kilimanjaro")

# Versions that deleted only the session or user row left content behind. Its ID stays blocked until the
# content is removed, so nobody inherits it.
owned = f"project_id = '{account['project']['id']}'"
store("Serengeti")
run_sql(f"UPDATE sessions SET deleted_at = NOW() WHERE {owned} AND deleted_at IS NULL")
create_session(expected=409)
call("DELETE", "/cluster/v1/sessions/del-session", 404)
create_session()
assert_empty("Serengeti")

# Graph text can outlive its messages in the same way. A new session clears it.
store("Limpopo")
run_sql(f"UPDATE messages SET deleted_at = NOW() WHERE {owned}")
run_sql(f"UPDATE sessions SET deleted_at = NOW() WHERE {owned} AND deleted_at IS NULL")
create_session()
assert_empty("Limpopo")

store("Okavango")
run_sql(f"UPDATE users SET deleted_at = NOW() WHERE {owned} AND deleted_at IS NULL")
create_user(expected=409)
call("DELETE", "/cluster/v1/users/del-user")
create_user()
create_session()
assert_empty("Okavango")
print("User and session type deletion E2E checks passed")
