import test from "node:test";
import assert from "node:assert/strict";
import {
  Aionis,
  AionisOptions,
  AuthError,
  QuotaExceededError,
  RateLimitError,
} from "../src/index";

test("Aionis TypeScript SDK endpoints, headers, and typed errors", async () => {
  const calls: Array<{ url: string; init?: RequestInit }> = [];

  const mockFetch: typeof fetch = async (input, init) => {
    const url = String(input);
    calls.push({ url, init });

    if (url.includes("/memories/?") && init?.method === "POST") {
      return new Response(JSON.stringify({ message: "Memory created" }), { status: 201 });
    }
    if (url.includes("/memories/search?")) {
      return new Response(JSON.stringify({ messages: [], facts: [], total_count: 0 }), { status: 200 });
    }
    if (url.includes("/knowledge/?") && init?.method === "GET") {
      return new Response(
        JSON.stringify({ messages: [], facts: [{ content: "Acme" }], total_count: 1 }),
        { status: 200 }
      );
    }
    if (url.endsWith("/control/v1/usage")) {
      return new Response(JSON.stringify({ plan_tier: "free", project_id: "p1" }), { status: 200 });
    }
    return new Response(JSON.stringify({ error: "not found" }), { status: 404 });
  };

  const client = new Aionis({
    apiKey: "aionis_live_ts123",
    baseUrl: "http://aionis.test",
    agentId: "agent-1",
    userId: "user-1",
    openaiApiKey: "sk-byok",
    fetchImpl: mockFetch,
  });

  const addRes = await client.addMemory("sess-1", [{ role: "user", content: "hello" }]);
  assert.equal(addRes.message, "Memory created");

  const memRes = await client.searchMemory("sess-1", "hello", 5);
  assert.equal(memRes.total_count, 0);

  const kgRes = await client.searchKnowledge("sess-1", "Acme", 5);
  assert.equal(kgRes.total_count, 1);

  const usage = await client.getUsage();
  assert.equal(usage.plan_tier, "free");

  const headers = calls[0].init?.headers as Record<string, string>;
  assert.equal(headers["Authorization"], "Bearer aionis_live_ts123");
  assert.equal(headers["X-OpenAI-API-Key"], "sk-byok");
  assert.ok(calls[0].url.includes("agent_id=agent-1"));
  assert.ok(calls[0].url.includes("user_id=user-1"));
});

test("Aionis TypeScript SDK requires baseUrl", () => {
  // JavaScript callers have no type check, so the constructor must reject these.
  for (const options of [undefined, {}, { baseUrl: "" }, { baseUrl: "  " }]) {
    assert.throws(() => new Aionis(options as unknown as AionisOptions), /baseUrl is required/);
  }
});

test("Aionis TypeScript SDK maps 401/402/429 to typed errors", async () => {
  const makeClient = (status: number) =>
    new Aionis({
      apiKey: "aionis_live_ts123",
      baseUrl: "http://aionis.test",
      agentId: "agent-1",
      userId: "user-1",
      fetchImpl: async () => new Response(JSON.stringify({ error: `err ${status}` }), { status }),
    });

  await assert.rejects(
    () => makeClient(402).addMemory("s1", [{ role: "user", content: "hi" }]),
    QuotaExceededError
  );
  await assert.rejects(() => makeClient(429).getUsage(), RateLimitError);
  await assert.rejects(() => makeClient(401).getUsage(), AuthError);
});
