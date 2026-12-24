import time
import unittest
from unittest.mock import AsyncMock, MagicMock

from internal.knowledge.python import worker_server  # noqa: F401  (adds this directory to sys.path)
from knowledge_service import AionisKnowledgeService, find_entities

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
        indexed = MagicMock()
        indexed.single = AsyncMock(return_value={"message_uuids": ["m9"]})
        tx = MagicMock()
        tx.run = AsyncMock(side_effect=[matched, removed, indexed])
        
        async def execute_write(work):
            return await work(tx)

        self.session.execute_write = execute_write

        result = await self.service.delete_messages(GROUP, "a1", ["m1"], "Session sess-1 Agent a1")

        self.assertEqual(result, {"episodes": [["m1", "m2"], []], "indexed_message_uuids": ["m9"]})
        params = tx.run.await_args_list[0].kwargs
        self.assertEqual((params["project_id"], params["group_id"], params["agent_id"]), (PROJECT, GROUP, "a1"))
        self.assertEqual(tx.run.await_args_list[1].kwargs["episode_uuids"], ["ep-1", "old"])

    async def test_delete_group_is_scoped_to_one_session(self):
        tx = MagicMock()
        tx.run = AsyncMock(return_value=MagicMock(consume=AsyncMock()))

        async def execute_write(work):
            return await work(tx)

        self.session.execute_write = execute_write
        await self.service.delete_group(GROUP)
        tx.run.assert_awaited_once()
        self.assertEqual(tx.run.await_args.kwargs, {"project_id": PROJECT, "group_id": GROUP})

    async def test_search_uses_the_meaningful_words_of_a_question(self):
        async def records():
            return
            yield

        self.session.run.return_value = records()
        await self.service.search("Who does Alice manage?", [GROUP])
        self.assertEqual(self.session.run.await_args.kwargs["terms"], ["alice", "manage"])

    async def extract(self, text):
        extractor = self.service.knowledge_extractor
        episode = MagicMock(content=text, group_id=GROUP)
        nodes = await extractor.extract_nodes(episode)
        edges = await extractor.extract_edges(nodes, episode)
        names = {n.uuid: n.name for n in nodes}
        return [n.name for n in nodes], [
            (names[e.source_node_uuid], e.relation_type, names[e.target_node_uuid]) for e in edges]

    async def test_extracts_entities_and_direction_of_relationships(self):
        for text, entities, relations in (
            ("user: Alice manages Bob.", ["Alice", "Bob"], [("Alice", "manages", "Bob")]),
            ("user: The report was created by Mary Jones", ["report", "Mary Jones"], [("Mary Jones", "created", "report")]),
            ("user: I like it a lot\nassistant: that is nice", [], []),
            ("user: Alice left.\nassistant: Bob manages Carol", ["Alice", "Bob", "Carol"], [("Bob", "manages", "Carol")]),
        ):
            with self.subTest(text=text):
                self.assertEqual(await self.extract(text), (entities, relations))

    def test_finds_structured_values_whole(self):
        text = "Mail bob.lee@acme.co.uk before 2026-01-31 about $1,250.00 at https://acme.com/pay"
        names = [name for _, _, name in find_entities(text)]
        for value in ("bob.lee@acme.co.uk", "2026-01-31", "$1,250.00", "https://acme.com/pay"):
            self.assertIn(value, names)

    async def test_extraction_work_is_bounded_for_hostile_text(self):
        size = 1_500_000  # 30 messages of 50,000 characters
        for unit in ("Aa bb ", "A-", "a.", "a@", "a.a@", "A manages B ", "manages ", "$1 ", "The ", "www."):
            with self.subTest(unit=unit):
                started = time.perf_counter()
                nodes, edges = await self.extract(unit * (size // len(unit)))
                self.assertLess(time.perf_counter() - started, 1)
                self.assertLessEqual(len(nodes), 20)
                self.assertLessEqual(len(edges), 15)

    async def test_search_terms_are_limited(self):
        async def records():
            return
            yield

        self.session.run.return_value = records()
        await self.service.search(" ".join(f"w{i}" for i in range(500)), [GROUP])
        self.assertEqual(len(self.session.run.await_args.kwargs["terms"]), 32)


if __name__ == "__main__":
    unittest.main()
