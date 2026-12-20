"""
Input validation helpers for Aionis MCP tools and client.
Prevents path traversal and URL manipulation when interpolating identifiers into API paths.
"""

from typing import Any
import re

_SAFE_ID_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$")


def validate_identifier(value: Any, field_name: str) -> str:
    """Validate that an identifier (session_id, agent_id, user_id) is safe for URL path/query use."""
    if not isinstance(value, str) or not value:
        raise ValueError(f"Invalid {field_name}: must be a non-empty string")
    if ".." in value or "/" in value or "\\" in value:
        raise ValueError(f"Invalid {field_name}: path traversal characters are not allowed")
    if not _SAFE_ID_RE.match(value):
        raise ValueError(
            f"Invalid {field_name}: must match ^[A-Za-z0-9][A-Za-z0-9._-]{{0,127}}$"
        )
    return value
