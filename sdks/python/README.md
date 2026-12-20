# Aionis Python SDK

Official Python client for **Aionis** (`https://api.aionis.dev`).

```python
from aionis import AionisClient

client = AionisClient(api_key="aionis_live_YOUR_KEY", agent_id="researcher", user_id="user-1")
client.add_memory("session-1", [{"role": "user", "content": "Acme Corp signed a Q4 contract."}])
results = client.search_knowledge("session-1", "Acme Corp")
```
