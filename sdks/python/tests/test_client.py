import json
import sys
from pathlib import Path
import unittest

import httpx

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from aionis import (
    AionisClient,
    AsyncAionisClient,
    AuthError,
    QuotaExceededError,
    RateLimitError,
)


class TestAionisPythonSDK(unittest.TestCase):
    def test_sync_client_endpoints_and_headers(self):
        captured = []

        def handler(request: httpx.Request) -> httpx.Response:
            captured.append(request)
            if request.url.path == "/sessions/v1/sess-1/memories/" and request.method == "POST":
                return httpx.Response(201, json={"message": "Memory created"})
            if request.url.path == "/sessions/v1/sess-1/memories/search":
                return httpx.Response(200, json={"messages": [], "facts": [], "total_count": 0})
            if request.url.path == "/sessions/v1/sess-1/knowledge/" and request.method == "GET":
                return httpx.Response(200, json={"messages": [], "facts": [{"content": "Acme"}], "total_count": 1})
            if request.url.path == "/control/v1/usage":
                return httpx.Response(200, json={"plan_tier": "free", "project_id": "p1"})
            return httpx.Response(404, json={"error": "not found"})

        client = AionisClient(
            api_key="aionis_live_test123",
            base_url="http://aionis.test",
            agent_id="agent-1",
            user_id="user-1",
            openai_api_key="sk-byok",
            transport=httpx.MockTransport(handler),
        )

        res = client.add_memory("sess-1", [{"role": "user", "content": "hello"}])
        self.assertEqual(res["message"], "Memory created")

        mem_res = client.search_memory("sess-1", "hello", limit=5)
        self.assertEqual(mem_res["total_count"], 0)

        kg_res = client.search_knowledge("sess-1", "Acme", limit=5)
        self.assertEqual(kg_res["total_count"], 1)

        usage = client.get_usage()
        self.assertEqual(usage["plan_tier"], "free")

        self.assertEqual(captured[0].headers["Authorization"], "Bearer aionis_live_test123")
        self.assertEqual(captured[0].headers["X-OpenAI-API-Key"], "sk-byok")
        self.assertEqual(captured[0].url.params["agent_id"], "agent-1")
        self.assertEqual(captured[0].url.params["user_id"], "user-1")
        self.assertEqual(json.loads(captured[0].content)["messages"][0]["content"], "hello")
        client.close()

    def test_base_url_is_required(self):
        for client_class in (AionisClient, AsyncAionisClient):
            for kwargs in ({}, {"base_url": ""}, {"base_url": "  "}):
                with self.subTest(client=client_class.__name__, kwargs=kwargs):
                    with self.assertRaisesRegex(ValueError, "base_url is required"):
                        client_class(api_key="aionis_live_test123", **kwargs)

    def test_typed_exceptions(self):
        def make_client(status_code: int, body: dict) -> AionisClient:
            return AionisClient(
                api_key="aionis_live_test123",
                base_url="http://aionis.test",
                agent_id="agent-1",
                user_id="user-1",
                transport=httpx.MockTransport(lambda _: httpx.Response(status_code, json=body)),
            )

        with self.assertRaises(QuotaExceededError):
            make_client(402, {"error": "quota exceeded"}).add_memory("s1", [{"role": "user", "content": "hi"}])

        with self.assertRaises(RateLimitError):
            make_client(429, {"error": "rate limited"}).get_usage()

        with self.assertRaises(AuthError):
            make_client(401, {"error": "unauthorized"}).get_usage()


class TestAsyncAionisPythonSDK(unittest.IsolatedAsyncioTestCase):
    async def test_async_client(self):
        async def handler(request: httpx.Request) -> httpx.Response:
            return httpx.Response(200, json={"plan_tier": "pro"})

        async with AsyncAionisClient(
            api_key="aionis_live_async",
            base_url="http://aionis.test",
            transport=httpx.MockTransport(handler),
        ) as client:
            usage = await client.get_usage()
            self.assertEqual(usage["plan_tier"], "pro")


if __name__ == "__main__":
    unittest.main()
