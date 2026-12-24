# Aionis Python SDK

Python client for **Aionis**. Set `base_url` to the address of your own server. It is required.

```python
from aionis import AionisClient

client = AionisClient(
    api_key="aionis_live_YOUR_KEY",
    base_url="http://localhost:8080",
    agent_id="researcher",
    user_id="user-1",
)
client.add_memory("session-1", [{"role": "user", "content": "Acme Corp signed a Q4 contract."}])
results = client.search_knowledge("session-1", "Acme Corp")
```
