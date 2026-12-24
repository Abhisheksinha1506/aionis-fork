from __future__ import annotations

from typing import Any, Dict, List, Optional
import httpx


class AionisError(Exception):
    """Base exception for all Aionis API errors."""

    def __init__(self, message: str, status_code: Optional[int] = None, payload: Optional[Dict[str, Any]] = None):
        super().__init__(message)
        self.status_code = status_code
        self.payload = payload or {}


class AuthError(AionisError):
    """Raised on 401 Unauthorized or 403 Forbidden responses."""


class QuotaExceededError(AionisError):
    """Raised on 402 Payment Required when plan message or episode quota is exceeded."""


class RateLimitError(AionisError):
    """Raised on 429 Too Many Requests when per-project rate limit is exceeded."""


def _raise_for_status(response: httpx.Response) -> None:
    if response.status_code < 400:
        return
    try:
        payload = response.json()
    except Exception:
        payload = {"error": response.text}

    msg = payload.get("error") or payload.get("detail") or f"HTTP {response.status_code}"
    if response.status_code in (401, 403):
        raise AuthError(msg, status_code=response.status_code, payload=payload)
    if response.status_code == 402:
        raise QuotaExceededError(msg, status_code=402, payload=payload)
    if response.status_code == 429:
        raise RateLimitError(msg, status_code=429, payload=payload)
    raise AionisError(msg, status_code=response.status_code, payload=payload)


class _BaseClient:
    def __init__(
        self,
        api_key: str = "",
        base_url: str = "",
        agent_id: str = "",
        user_id: str = "",
        timeout: float = 30.0,
        openai_api_key: Optional[str] = None,
    ):
        base_url = base_url.strip()
        if not base_url:
            raise ValueError('base_url is required, for example "http://localhost:8080"')
        self.base_url = base_url.rstrip("/")
        self.api_key = api_key.strip()
        self.agent_id = agent_id
        self.user_id = user_id
        self.timeout = timeout
        self.openai_api_key = openai_api_key.strip() if openai_api_key else None

    def _headers(self) -> Dict[str, str]:
        headers: Dict[str, str] = {"Content-Type": "application/json"}
        if self.api_key:
            headers["Authorization"] = f"Bearer {self.api_key}"
        if self.openai_api_key:
            headers["X-OpenAI-API-Key"] = self.openai_api_key
        return headers

    def _session_params(
        self,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
        **extra: Any,
    ) -> Dict[str, Any]:
        aid = agent_id or self.agent_id
        uid = user_id or self.user_id
        if not aid or not uid:
            raise ValueError("agent_id and user_id are required")
        params: Dict[str, Any] = {"agent_id": aid, "user_id": uid}
        for k, v in extra.items():
            if v is not None:
                params[k] = v
        return params


class AionisClient(_BaseClient):
    """Synchronous Aionis HTTP client. Raises ValueError without a base_url."""

    def __init__(
        self,
        api_key: str = "",
        base_url: str = "",
        agent_id: str = "",
        user_id: str = "",
        timeout: float = 30.0,
        openai_api_key: Optional[str] = None,
        transport: Optional[httpx.BaseTransport] = None,
    ):
        super().__init__(api_key, base_url, agent_id, user_id, timeout, openai_api_key)
        self._client = httpx.Client(
            base_url=self.base_url,
            timeout=self.timeout,
            headers=self._headers(),
            transport=transport,
        )

    def close(self) -> None:
        self._client.close()

    def __enter__(self) -> "AionisClient":
        return self

    def __exit__(self, *args: Any) -> None:
        self.close()

    def _request(self, method: str, path: str, **kwargs: Any) -> Dict[str, Any]:
        resp = self._client.request(method, path, **kwargs)
        _raise_for_status(resp)
        return resp.json()

    def add_memory(
        self,
        session_id: str,
        messages: List[Dict[str, Any]],
        metadata: Optional[Dict[str, Any]] = None,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        body: Dict[str, Any] = {"messages": messages}
        if metadata is not None:
            body["metadata"] = metadata
        return self._request("POST", f"/sessions/v1/{session_id}/memories/", params=params, json=body)

    def get_memory(
        self,
        session_id: str,
        last_n: int = 10,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id, last_n=last_n)
        return self._request("GET", f"/sessions/v1/{session_id}/memories/", params=params)

    def search_memory(
        self,
        session_id: str,
        query: str,
        limit: int = 10,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id, query=query, limit=limit)
        return self._request("GET", f"/sessions/v1/{session_id}/memories/search", params=params)

    def delete_memory(
        self,
        session_id: str,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        return self._request("DELETE", f"/sessions/v1/{session_id}/memories/", params=params)

    def add_knowledge(
        self,
        session_id: str,
        messages: List[Dict[str, Any]],
        metadata: Optional[Dict[str, Any]] = None,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        body: Dict[str, Any] = {"messages": messages}
        if metadata is not None:
            body["metadata"] = metadata
        return self._request("POST", f"/sessions/v1/{session_id}/knowledge/", params=params, json=body)

    def update_knowledge(
        self,
        session_id: str,
        messages: List[Dict[str, Any]],
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        return self._request("PUT", f"/sessions/v1/{session_id}/knowledge/", params=params, json={"messages": messages})

    def search_knowledge(
        self,
        session_id: str,
        query: str,
        limit: int = 10,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id, query=query, limit=limit)
        return self._request("GET", f"/sessions/v1/{session_id}/knowledge/", params=params)

    def get_usage(self) -> Dict[str, Any]:
        return self._request("GET", "/control/v1/usage")


class AsyncAionisClient(_BaseClient):
    """Asynchronous Aionis HTTP client. Raises ValueError without a base_url."""

    def __init__(
        self,
        api_key: str = "",
        base_url: str = "",
        agent_id: str = "",
        user_id: str = "",
        timeout: float = 30.0,
        openai_api_key: Optional[str] = None,
        transport: Optional[httpx.AsyncBaseTransport] = None,
    ):
        super().__init__(api_key, base_url, agent_id, user_id, timeout, openai_api_key)
        self._client = httpx.AsyncClient(
            base_url=self.base_url,
            timeout=self.timeout,
            headers=self._headers(),
            transport=transport,
        )

    async def aclose(self) -> None:
        await self._client.aclose()

    async def __aenter__(self) -> "AsyncAionisClient":
        return self

    async def __aexit__(self, *args: Any) -> None:
        await self.aclose()

    async def _request(self, method: str, path: str, **kwargs: Any) -> Dict[str, Any]:
        resp = await self._client.request(method, path, **kwargs)
        _raise_for_status(resp)
        return resp.json()

    async def add_memory(
        self,
        session_id: str,
        messages: List[Dict[str, Any]],
        metadata: Optional[Dict[str, Any]] = None,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        body: Dict[str, Any] = {"messages": messages}
        if metadata is not None:
            body["metadata"] = metadata
        return await self._request("POST", f"/sessions/v1/{session_id}/memories/", params=params, json=body)

    async def get_memory(
        self,
        session_id: str,
        last_n: int = 10,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id, last_n=last_n)
        return await self._request("GET", f"/sessions/v1/{session_id}/memories/", params=params)

    async def search_memory(
        self,
        session_id: str,
        query: str,
        limit: int = 10,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id, query=query, limit=limit)
        return await self._request("GET", f"/sessions/v1/{session_id}/memories/search", params=params)

    async def delete_memory(
        self,
        session_id: str,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        return await self._request("DELETE", f"/sessions/v1/{session_id}/memories/", params=params)

    async def add_knowledge(
        self,
        session_id: str,
        messages: List[Dict[str, Any]],
        metadata: Optional[Dict[str, Any]] = None,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        body: Dict[str, Any] = {"messages": messages}
        if metadata is not None:
            body["metadata"] = metadata
        return await self._request("POST", f"/sessions/v1/{session_id}/knowledge/", params=params, json=body)

    async def update_knowledge(
        self,
        session_id: str,
        messages: List[Dict[str, Any]],
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id)
        return await self._request("PUT", f"/sessions/v1/{session_id}/knowledge/", params=params, json={"messages": messages})

    async def search_knowledge(
        self,
        session_id: str,
        query: str,
        limit: int = 10,
        agent_id: Optional[str] = None,
        user_id: Optional[str] = None,
    ) -> Dict[str, Any]:
        params = self._session_params(agent_id, user_id, query=query, limit=limit)
        return await self._request("GET", f"/sessions/v1/{session_id}/knowledge/", params=params)

    async def get_usage(self) -> Dict[str, Any]:
        return await self._request("GET", "/control/v1/usage")
