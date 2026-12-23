import unittest
from unittest.mock import AsyncMock, MagicMock

from internal.knowledge.python import worker_server  # noqa: F401  (adds this directory to sys.path)
from knowledge_service import AionisKnowledgeService

PROJECT = "11111111-1111-1111-1111-111111111111"
GROUP = f"{PROJECT}:sess-1"


class TestKnowledgeService(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.service = AionisKnowledgeService("bolt://unused", "neo4j", "unused")
        self.session = MagicMock()
        self.session.run = AsyncMock()
        self.service.neo4j_driver = MagicMock()
        self.service.neo4j_driver.session.return_value.__aenter__ = AsyncMock(return_value=self.session)
        self.service.neo4j_driver.session.return_value.__aexit__ = AsyncMock(return_value=False)

    async def test_episode_stores_message_uuids_and_agent(self):
        await self.service.add_episode("ep", "Alice", "src", GROUP, message_uuids=["m1"], agent_id="a1")
        params = self.session.run.await_args_list[0].kwargs
        self.assertEqual(params["message_uuids"], ["m1"])
        self.assertEqual(params["agent_id"], "a1")

    async def test_extraction_excludes_earlier_episode_text(self):
        await self.service.add_episode("ep1", "Zanzibar", "src", GROUP)
        self.session.run.reset_mock()
        await self.service.add_episode("ep2", "Kafka", "src", GROUP)
        for call in self.session.run.await_args_list:
            self.assertNotIn("zanzibar", str(call.kwargs).lower())

    async def test_delete_is_scoped_and_returns_episode_messages(self):
        matched = MagicMock()
        matched.data = AsyncMock(return_value=[{"uuid": "ep-1", "message_uuids": ["m1", "m2"]}, {"uuid": "old", "message_uuids": None}])
        removed = MagicMock(consume=AsyncMock())
        legacy = MagicMock()
        legacy.single = AsyncMock(return_value={"kept": 3})
        tx = MagicMock()
        tx.run = AsyncMock(side_effect=[matched, removed, legacy])
        
        async def execute_write(work):
            return await work(tx)

        self.session.execute_write = execute_write

        result = await self.service.delete_messages(GROUP, "a1", ["m1"], "Session sess-1 Agent a1", "2026-01-01T00:00:00Z")

        self.assertEqual(result, {"episodes": [["m1", "m2"], []], "legacy_episodes_kept": 3})
        params = tx.run.await_args_list[0].kwargs
        self.assertEqual((params["project_id"], params["group_id"], params["agent_id"]), (PROJECT, GROUP, "a1"))
        self.assertEqual(tx.run.await_args_list[1].kwargs["episode_uuids"], ["ep-1", "old"])


if __name__ == "__main__":
    unittest.main()
