import unittest
from unittest.mock import AsyncMock, MagicMock

from internal.mcp.tools.memory_tools import MemoryTools

ARGS = {"session_id": "s1", "agent_id": "a1", "user_id": "u1"}


class TestDeleteMemoryTool(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.client = MagicMock()
        self.client.delete_memory = AsyncMock(return_value={"deleted_count": 1})
        self.tools = MemoryTools(self.client)

    async def test_reports_server_count(self):
        result = await self.tools.handle_delete_memory({**ARGS, "message_uuids": ["m1", "missing"]})
        self.assertIn("deleted 1 memories", result[0].text)

    async def test_rejects_missing_or_empty_uuids(self):
        for args in (ARGS, {**ARGS, "message_uuids": []}):
            with self.subTest(args=args):
                result = await self.tools.handle_delete_memory(args)
                self.assertIn("Error", result[0].text)
        self.client.delete_memory.assert_not_awaited()


if __name__ == "__main__":
    unittest.main()
