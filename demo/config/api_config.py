"""Demo settings, read from environment variables."""

import os
from typing import Dict

from dotenv import load_dotenv

load_dotenv()


class APIConfig:
    """Server, API key and Claude settings for the demo."""

    def __init__(self):
        self.aionis_base_url = os.getenv("AIONIS_BASE_URL", "http://localhost:8080").rstrip("/")
        # Project API key with the session:rw and cluster:admin scopes. The key from signup has both.
        self.aionis_api_key = os.getenv("AIONIS_API_KEY", "")
        self.claude_model = os.getenv("DEMO_CLAUDE_MODEL", "claude-opus-5-6")
        self.verbose_logging = os.getenv("DEMO_VERBOSE", "true").lower() == "true"

    def aionis_headers(self) -> Dict[str, str]:
        """Headers for calls to the Aionis server."""
        return {"Authorization": f"Bearer {self.aionis_api_key}"} if self.aionis_api_key else {}


# Global config instance
api_config = APIConfig()
