"""Setup calls for the demo: users, agents, the agent group and sessions.

They use the /cluster/v1 endpoints, which need a project API key with the cluster:admin scope.
"""

from typing import Any, Dict, Iterable, List

import requests

from config.api_config import api_config

DEMO_USER = "demo_user"
AGENT_GROUP = "default"
SESSION_TYPE = "default"
REQUEST_TIMEOUT_SECONDS = 30


class AionisSetupError(RuntimeError):
    """Raised when the Aionis server rejects a setup call."""


def _call(method: str, path: str, allowed: Iterable[int], json: Dict[str, Any] = None) -> requests.Response:
    """Call the server. Raises AionisSetupError unless the status is in allowed."""
    response = requests.request(
        method, f"{api_config.aionis_base_url}{path}", json=json,
        headers=api_config.aionis_headers(), timeout=REQUEST_TIMEOUT_SECONDS,
    )
    if response.status_code not in allowed:
        raise AionisSetupError(f"{method} {path} returned {response.status_code}: {response.text}")
    return response


def check_server() -> None:
    """Raise if the server is not reachable or not healthy."""
    _call("GET", "/health", (200,))


def missing_agents(agent_ids: List[str]) -> List[str]:
    """Return the agents that are not registered or not in the group the demo sessions allow."""
    members = _group_members()
    return [agent_id for agent_id in agent_ids if agent_id not in members or not _agent_exists(agent_id)]


def _group_members() -> List[str]:
    return _call("GET", f"/cluster/v1/agent-groups/{AGENT_GROUP}", (200,)).json()["agent_ids"] or []


def _agent_exists(agent_id: str) -> bool:
    return _call("GET", f"/cluster/v1/agents/{agent_id}", (200, 404)).status_code == 200


def register_user(user_id: str) -> None:
    """Create the user. An existing user is left as it is."""
    _call("POST", "/cluster/v1/users/", (201, 409), {"user_id": user_id, "name": "Demo User"})


def register_agent(agent_id: str, name: str, permission: str, guest: bool = False) -> None:
    """Create the agent. An existing agent is left as it is."""
    if not _agent_exists(agent_id):
        _call("POST", "/cluster/v1/agents/", (201,),
              {"agent_id": agent_id, "name": name, "permission": permission, "guest": guest})


def allow_agents(agent_ids: List[str]) -> None:
    """Add the agents to the group that may use the demo sessions. Current members stay."""
    members = _group_members()
    added = [agent_id for agent_id in agent_ids if agent_id not in members]
    if added:
        _call("PUT", f"/cluster/v1/agent-groups/{AGENT_GROUP}", (200,),
              {"variable": "agent_ids", "value": members + added})


def create_session(session_id: str, user_id: str, name: str) -> None:
    """Create a session that every agent in the group can use."""
    _call("POST", "/cluster/v1/sessions/", (201,),
          {"session_id": session_id, "user_id": user_id, "session_type_id": SESSION_TYPE, "session_name": name})
