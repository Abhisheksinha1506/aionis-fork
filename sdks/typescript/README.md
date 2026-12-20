# Aionis TypeScript SDK

Official zero-dependency TypeScript/JavaScript client for **Aionis** (`https://api.aionis.dev`).

```ts
import { Aionis } from "@aionis/sdk";

const aionis = new Aionis({ apiKey: "aionis_live_YOUR_KEY", agentId: "researcher", userId: "user-1" });
await aionis.addMemory("session-1", [{ role: "user", content: "Acme Corp signed a Q4 contract." }]);
const results = await aionis.searchKnowledge("session-1", "Acme Corp");
```
