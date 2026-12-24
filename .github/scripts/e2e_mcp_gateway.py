"""E2E check: a real MCP client reaches its own project's memory through the HTTP gateway."""

import asyncio
import os

import httpx
from mcp import ClientSession
from mcp.client.sse import sse_client

GATEWAY = os.getenv("AIONIS_MCP_URL", "http://127.0.0.1:8092")
SCOPE = {"session_id": "mcp-session", "agent_id": "mcp-agent", "user_id": "mcp-user"}

api = httpx.Client(base_url=os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080"), timeout=30)


def create_project(name):
    """Sign up a project with one session, and return its API key."""
    def post(path, body, method="POST"):
        resp = api.request(method, path, json=body, headers=headers)
        resp.raise_for_status()
        return resp.json()

    headers = {}
    key = post("/control/v1/signup", {"name": name})["api_key"]
    headers["Authorization"] = f"Bearer {key}"
    post("/cluster/v1/users/", {"user_id": "mcp-user", "name": "CI"})
    post("/cluster/v1/agents/", {"agent_id": "mcp-agent", "name": "CI", "permission": "crud"})
    post("/cluster/v1/agent-groups/default", {"variable": "agent_ids", "value": ["mcp-agent"]}, "PUT")
    post("/cluster/v1/sessions/", {"session_id": "mcp-session", "user_id": "mcp-user", "session_type_id": "default"})
    return key


async def remember(key, word):
    """Store word over MCP and return the text of a search for it, and of a search for "Everest"."""
    async with sse_client(f"{GATEWAY}/mcp", headers={"Authorization": f"Bearer {key}"}) as streams:
        async with ClientSession(*streams) as session:
            await session.initialize()
            tools = {tool.name for tool in (await session.list_tools()).tools}
            assert {"add_memory", "search_memory", "delete_memory", "search_knowledge"} <= tools, tools
            message = {"role": "user", "role_type": "user", "content": f"The peak is {word}"}
            await session.call_tool("add_memory", {**SCOPE, "messages": [message]})
            found = []
            for query in (word, "Everest"):
                result = await session.call_tool("search_memory", {**SCOPE, "query": query})
                found.append(result.content[0].text)
            return found


async def main():
    own, other = create_project("MCP One"), create_project("MCP Two")
    results = await asyncio.gather(remember(own, "Everest"), remember(other, "Denali"))
    assert "The peak is Everest" in results[0][0], results
    assert "The peak is Denali" in results[1][0], results
    assert "The peak is Everest" not in results[1][1], results


asyncio.run(main())
print("MCP gateway E2E checks passed")
