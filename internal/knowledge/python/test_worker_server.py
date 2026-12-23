import unittest
from unittest.mock import AsyncMock, MagicMock

from fastapi.testclient import TestClient

from internal.knowledge.python import worker_server


class TestWorkerServer(unittest.TestCase):
    def setUp(self):
        self.orig_emb = worker_server.state.embedding_service
        self.orig_kg = worker_server.state.knowledge_service
        self.orig_ready = worker_server.state.neo4j_ready
        self.orig_err = worker_server.state.neo4j_error

        mock_emb = MagicMock()
        mock_emb.model_name = "all-MiniLM-L6-v2"
        mock_emb.generate_embeddings.return_value = [[0.1] * 384]

        mock_kg = MagicMock()
        mock_kg.add_episode = AsyncMock(return_value={
            "episode_uuid": "ep-1",
            "episode_name": "ep",
            "nodes_created": 1,
            "edges_created": 1,
            "node_uuids": ["n1"],
            "edge_uuids": ["e1"],
        })
        mock_kg.search = AsyncMock(return_value={"results": [], "count": 0})
        mock_kg.get_episodes = AsyncMock(return_value={"episodes": [], "count": 0})

        mock_kg.delete_messages = AsyncMock(return_value={"episodes": [["m1"]], "legacy_episodes_kept": 0})

        self.mock_kg = mock_kg
        worker_server.state.embedding_service = mock_emb
        worker_server.state.knowledge_service = mock_kg
        worker_server.state.neo4j_ready = True
        worker_server.state.neo4j_error = None

        # Use TestClient without triggering lifespan (which connects to real Neo4j)
        self.client = TestClient(worker_server.app)

    def tearDown(self):
        worker_server.state.embedding_service = self.orig_emb
        worker_server.state.knowledge_service = self.orig_kg
        worker_server.state.neo4j_ready = self.orig_ready
        worker_server.state.neo4j_error = self.orig_err

    def test_health_and_embed_and_knowledge_routes(self):
        resp = self.client.get("/health")
        self.assertEqual(resp.status_code, 200)
        self.assertEqual(resp.json()["status"], "healthy")

        emb_resp = self.client.post("/embed", json={"texts": ["hello world"]})
        self.assertEqual(emb_resp.status_code, 200)
        self.assertEqual(len(emb_resp.json()["embeddings"][0]), 384)

        ep_resp = self.client.post("/knowledge/add-episode", json={
            "name": "ep",
            "content": "Acme signed a deal",
            "group_id": "proj:sess",
        })
        self.assertEqual(ep_resp.status_code, 200)
        self.assertEqual(ep_resp.json()["episode_uuid"], "ep-1")

        search_resp = self.client.post("/knowledge/search", json={"query": "Acme", "group_ids": ["proj:sess"]})
        self.assertEqual(search_resp.status_code, 200)
        self.assertEqual(search_resp.json()["count"], 0)

        eps_resp = self.client.post("/knowledge/episodes", json={"group_ids": ["proj:sess"], "last_n": 5})
        self.assertEqual(eps_resp.status_code, 200)
        self.assertEqual(eps_resp.json()["count"], 0)

    def test_delete_messages_route(self):
        body = {"group_id": "proj:sess", "agent_id": "a1", "message_uuids": ["m1"], "source_description": "src"}
        resp = self.client.post("/knowledge/delete-messages", json=body)
        self.assertEqual(resp.status_code, 200)
        self.assertEqual(resp.json()["episodes"], [["m1"]])
        self.mock_kg.delete_messages.assert_awaited_once_with(**body, oldest_survivor_at=None)

        for missing in ("group_id", "agent_id", "message_uuids"):
            bad = {**body, missing: [] if missing == "message_uuids" else ""}
            self.assertEqual(self.client.post("/knowledge/delete-messages", json=bad).status_code, 422)


if __name__ == "__main__":
    unittest.main()
