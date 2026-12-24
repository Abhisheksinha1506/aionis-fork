# Aionis TypeScript SDK

Zero-dependency TypeScript/JavaScript client for **Aionis**. Set `baseUrl` to the address of your own server. It is required.

```ts
import { Aionis } from "aionis-client";

const aionis = new Aionis({
  apiKey: "aionis_live_YOUR_KEY",
  baseUrl: "http://localhost:8080",
  agentId: "researcher",
  userId: "user-1",
});
await aionis.addMemory("session-1", [{ role: "user", content: "Acme Corp signed a Q4 contract." }]);
const results = await aionis.searchKnowledge("session-1", "Acme Corp");
```
