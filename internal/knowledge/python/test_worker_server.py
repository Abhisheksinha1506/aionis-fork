import asyncio
import os
import threading
import unittest
from unittest.mock import AsyncMock, MagicMock, patch

import httpx
from fastapi.testclient import TestClient

from internal.knowledge.python import worker_server


SECRET = "test-worker-secret"
AUTH_VARS = (
    "AIONIS_WORKER_SECRET", "AIONIS_ALLOW_DEFAULT_AUTH", "AIONIS_DEV_MODE", "AIONIS_ALLOW_MOCK_EMBEDDINGS",
)


def auth_env(**overrides):
    """Replace every worker authentication variable, clearing the ones not given."""
    return patch.dict(os.environ, {**dict.fromkeys(AUTH_VARS, ""), **overrides})


class TestWorkerServer(unittest.TestCase):
    def setUp(self):
        env = auth_env(AIONIS_WORKER_SECRET=SECRET)
        env.start()
        self.addCleanup(env.stop)

        self.orig_emb = worker_server.state.embedding_service
        self.orig_kg = worker_server.state.knowledge_service
        self.orig_ready = worker_server.state.neo4j_ready
        self.orig_err = worker_server.state.neo4j_error

        mock_emb = MagicMock()
        mock_emb.model_name = "all-MiniLM-L6-v2"
        mock_emb.active_model = "all-MiniLM-L6-v2"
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

        mock_kg.delete_messages = AsyncMock(return_value={"episodes": [["m1"]], "indexed_message_uuids": []})

        mock_kg.delete_group = AsyncMock()
        self.mock_kg = mock_kg
        worker_server.state.embedding_service = mock_emb
        worker_server.state.knowledge_service = mock_kg
        worker_server.state.neo4j_ready = True
        worker_server.state.neo4j_error = None

        # Use TestClient without triggering lifespan (which connects to real Neo4j)
        self.client = TestClient(worker_server.app, headers={"Authorization": f"Bearer {SECRET}"})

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
        self.assertEqual(emb_resp.json()["model"], "all-MiniLM-L6-v2")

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

    def test_mock_embeddings_need_opt_in(self):
        worker_server.state.embedding_service.active_model = "mock"
        health = self.client.get("/health")
        self.assertEqual(health.status_code, 503)
        self.assertIn("is not loaded", health.json()["error"])
        self.assertEqual(self.client.post("/embed", json={"texts": ["hello"]}).status_code, 503)
        worker_server.state.embedding_service.generate_embeddings.assert_not_called()

        with auth_env(AIONIS_WORKER_SECRET=SECRET, AIONIS_ALLOW_MOCK_EMBEDDINGS="true"):
            self.assertEqual(self.client.get("/health").json()["embedding_model"], "mock")
            self.assertEqual(self.client.post("/embed", json={"texts": ["hello"]}).json()["model"], "mock")

    def test_embedding_does_not_block_other_requests(self):
        started, release = threading.Event(), threading.Event()

        def slow_embeddings(texts):
            started.set()
            release.wait(5)
            return [[0.1] * 384 for _ in texts]

        worker_server.state.embedding_service.generate_embeddings.side_effect = slow_embeddings

        async def run():
            transport = httpx.ASGITransport(app=worker_server.app)
            headers = {"Authorization": f"Bearer {SECRET}"}
            async with httpx.AsyncClient(transport=transport, base_url="http://worker", headers=headers) as client:
                embedding = asyncio.create_task(client.post("/embed", json={"texts": ["slow"]}))
                try:
                    while not started.is_set():
                        await asyncio.sleep(0.01)
                    health = await client.get("/health")
                    self.assertFalse(embedding.done(), "the health check waited for the embedding")
                finally:
                    release.set()
                return health.status_code, (await embedding).status_code

        self.assertEqual(asyncio.run(asyncio.wait_for(run(), 10)), (200, 200))

    def test_delete_messages_route(self):
        body = {"group_id": "proj:sess", "agent_id": "a1", "message_uuids": ["m1"], "source_description": "src"}
        resp = self.client.post("/knowledge/delete-messages", json=body)
        self.assertEqual(resp.status_code, 200)
        self.assertEqual(resp.json()["episodes"], [["m1"]])
        self.mock_kg.delete_messages.assert_awaited_once_with(**body)

        for missing in ("group_id", "agent_id", "message_uuids"):
            bad = {**body, missing: [] if missing == "message_uuids" else ""}
            self.assertEqual(self.client.post("/knowledge/delete-messages", json=bad).status_code, 422)

    def test_delete_group_route(self):
        self.assertEqual(self.client.post("/knowledge/delete-group", json={"group_id": "proj:sess"}).status_code, 200)
        self.mock_kg.delete_group.assert_awaited_once_with("proj:sess")
        self.assertEqual(self.client.post("/knowledge/delete-group", json={"group_id": ""}).status_code, 422)

    def test_every_route_except_health_requires_the_secret(self):
        paths = [r.path for r in worker_server.app.routes if r.path != "/health"]
        self.assertIn("/knowledge/delete-messages", paths)
        for headers in ({}, {"Authorization": "Bearer wrong"}, {"Authorization": SECRET}, {"Authorization": "Bearer "}):
            client = TestClient(worker_server.app, headers=headers)
            self.assertEqual(client.get("/health").status_code, 200)
            for path in paths:
                with self.subTest(path=path, headers=headers):
                    self.assertEqual(client.post(path, json={}).status_code, 401)
        self.mock_kg.delete_messages.assert_not_awaited()

    def test_host_header_cannot_disguise_a_route_as_health(self):
        for host in ("x/health?", "x/health#", "x/health"):
            for route in worker_server.app.routes:
                if route.path == "/health":
                    continue
                with self.subTest(host=host, path=route.path):
                    client = TestClient(worker_server.app, headers={"Host": host})
                    self.assertEqual(client.post(route.path, json={}).status_code, 401)

    def test_missing_secret_is_refused_unless_opted_in(self):
        client = TestClient(worker_server.app)
        body = {"query": "x"}
        with auth_env():
            self.assertEqual(client.post("/knowledge/search", json=body).status_code, 401)
            with self.assertRaisesRegex(RuntimeError, "AIONIS_WORKER_SECRET"):
                with TestClient(worker_server.app):
                    pass
        for name in ("AIONIS_ALLOW_DEFAULT_AUTH", "AIONIS_DEV_MODE"):
            with self.subTest(name=name), auth_env(**{name: "true"}):
                self.assertEqual(client.post("/knowledge/search", json=body).status_code, 200)
        with auth_env(AIONIS_WORKER_SECRET=SECRET, AIONIS_DEV_MODE="true"):
            self.assertEqual(client.post("/knowledge/search", json=body).status_code, 401)


if __name__ == "__main__":
    unittest.main()
