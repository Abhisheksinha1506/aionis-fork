import asyncio
import os
import sys
import types
import unittest
from unittest.mock import AsyncMock, MagicMock, patch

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

    @unittest.skipIf(getattr(sys.modules["mcp"], "Tool", None) is MagicMock, "mcp is not installed")
    def test_only_stdio_uses_configured_api_key(self):
        from internal.mcp.server import AionisMCPServer

        async def auth_header(transport):
            server = AionisMCPServer()
            await server.setup(transport)
            await server.cleanup()
            return server.aionis_client.default_auth_header

        with patch.dict(os.environ, {"AIONIS_API_KEY": "aionis_live_own"}):
            self.assertEqual(asyncio.run(auth_header("stdio")), "Bearer aionis_live_own")
            for transport in ("sse", "streamable-http"):
                self.assertEqual(asyncio.run(auth_header(transport)), "")


if __name__ == "__main__":
    unittest.main()
