import asyncio
import sys
import types
import unittest
from unittest.mock import AsyncMock, MagicMock

try:
    import httpx  # noqa: F401
except ImportError:
    mock_httpx = types.ModuleType("httpx")
    mock_httpx.AsyncClient = MagicMock
    mock_httpx.RequestError = Exception
    sys.modules["httpx"] = mock_httpx

try:
    import mcp  # noqa: F401
except ImportError:
    mock_mcp = types.ModuleType("mcp")
    mock_mcp.Tool = MagicMock
    mock_mcp_types = types.ModuleType("mcp.types")
    mock_mcp_types.TextContent = MagicMock
    mock_mcp_types.EmbeddedResource = MagicMock
    mock_mcp_types.ImageContent = MagicMock
    sys.modules["mcp"] = mock_mcp
    sys.modules["mcp.types"] = mock_mcp_types

from internal.mcp.aionis_client import (
    AionisSessionClient,
    reset_request_auth_header,
    set_request_auth_header,
)


class TestMCPAuthForwarding(unittest.TestCase):
    def test_forwards_bearer_authorization_header(self):
        async def run():
            client = AionisSessionClient("http://localhost:8080")
            mock_resp = MagicMock()
            mock_resp.status_code = 200
            mock_resp.json.return_value = {"messages": []}
            client.client.request = AsyncMock(return_value=mock_resp)
            client.client.aclose = AsyncMock()

            token = set_request_auth_header("Bearer aionis_live_testkey123")
            try:
                await client.get_memory("sess1", "agent1", "user1", last_n=5)
            finally:
                reset_request_auth_header(token)
                await client.close()

            _, kwargs = client.client.request.call_args
            self.assertEqual(
                kwargs["headers"],
                {"Authorization": "Bearer aionis_live_testkey123"},
            )

        asyncio.run(run())


if __name__ == "__main__":
    unittest.main()
