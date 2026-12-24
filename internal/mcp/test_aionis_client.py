import unittest
from unittest.mock import AsyncMock

from internal.mcp.aionis_client import AionisSessionClient


class TestSearchMemory(unittest.IsolatedAsyncioTestCase):
    async def test_path_matches_the_route_without_a_redirect(self):
        client = AionisSessionClient.__new__(AionisSessionClient)
        client._make_request = AsyncMock(return_value={})
        await client.search_memory("s1", "a1", "u1", "invoice", min_score=0.5)
        method, path, params = client._make_request.await_args.args
        self.assertEqual((method, path), ("GET", "/sessions/v1/s1/memories/search"))
        self.assertEqual((params["q"], params["min_score"]), ("invoice", "0.5"))


if __name__ == "__main__":
    unittest.main()
