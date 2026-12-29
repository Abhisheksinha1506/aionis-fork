#!/usr/bin/env python3
"""
Persistent FastAPI worker service for Aionis.
Loads the sentence-transformers embedding model and Neo4j driver once at startup,
eliminating per-request Python subprocess spawning.
"""

import asyncio
from concurrent.futures import ThreadPoolExecutor
from contextlib import asynccontextmanager
import hmac
import logging
import os
from pathlib import Path
import sys
from typing import Any, Dict, List, Optional

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse
from pydantic import BaseModel, Field
import uvicorn

# Ensure repository root and local python directories are importable regardless of cwd
_THIS_DIR = Path(__file__).resolve().parent
_REPO_ROOT = _THIS_DIR.parent.parent.parent
_NUMA_PY_DIR = _REPO_ROOT / "internal" / "numa" / "python"
for _p in (str(_REPO_ROOT), str(_THIS_DIR), str(_NUMA_PY_DIR)):
    if _p not in sys.path:
        sys.path.insert(0, _p)

from embedding_service import RealEmbeddingService  # noqa: E402
from knowledge_service import AionisKnowledgeService  # noqa: E402

def _env(suffix: str, default: str = "") -> str:
    return os.getenv(f"AIONIS_{suffix}") or os.getenv(f"AIONIS_{suffix}") or default


logging.basicConfig(
    level=_env("WORKER_LOG_LEVEL", "INFO"),
    format="%(asctime)s - %(name)s - %(levelname)s - %(message)s",
)
logger = logging.getLogger("aionis-worker")


def _enabled(name: str) -> bool:
    return _env(name).lower() in ("1", "t", "true")


def _secret_optional() -> bool:
    """Report whether the operator opted in to running without a worker secret (local development)."""
    return any(_enabled(name) for name in ("ALLOW_DEFAULT_AUTH", "DEV_MODE"))


def _is_authorized(auth_header: str) -> bool:
    """Check the shared bearer secret in constant time. Without a configured secret, only opt-in passes."""
    secret = _env("WORKER_SECRET")
    if not secret:
        return _secret_optional()
    return hmac.compare_digest(auth_header.encode(), f"Bearer {secret}".encode())


class EmbedRequest(BaseModel):
    texts: List[str] = Field(..., min_length=1)
    model: str = "all-MiniLM-L6-v2"


class EmbedResponse(BaseModel):
    embeddings: List[List[float]]
    model: str


class AddEpisodeRequest(BaseModel):
    name: str
    content: str
    source_description: str = ""
    group_id: str = ""
    episode_type: str = "text"
    agent_id: str = ""
    message_uuids: List[str] = Field(default_factory=list)


class DeleteMessagesRequest(BaseModel):
    group_id: str = Field(..., min_length=1)
    agent_id: str = Field(..., min_length=1)
    message_uuids: List[str] = Field(..., min_length=1)
    source_description: str = Field(..., min_length=1)


class DeleteGroupRequest(BaseModel):
    group_id: str = Field(..., min_length=1)


class SearchKnowledgeRequest(BaseModel):
    query: str
    group_ids: Optional[List[str]] = None
    num_results: int = 10


class GetEpisodesRequest(BaseModel):
    group_ids: Optional[List[str]] = None
    last_n: int = 10


class WorkerState:
    embedding_service: Optional[RealEmbeddingService] = None
    knowledge_service: Optional[AionisKnowledgeService] = None
    neo4j_ready: bool = False
    neo4j_error: Optional[str] = None


state = WorkerState()

# The model runs outside the event loop, so a long batch does not hold up other requests. One thread only:
# the model's tokenizer is not safe for concurrent use.
_embedding_executor = ThreadPoolExecutor(max_workers=1, thread_name_prefix="embedding")


def _embedding_error() -> Optional[str]:
    """Return why embeddings cannot be produced, or None. Mock vectors have no meaning, so they need opt-in."""
    if state.embedding_service is None:
        return "embedding service not initialized"
    if state.embedding_service.active_model == "mock" and not _enabled("ALLOW_MOCK_EMBEDDINGS"):
        return (
            f"embedding model {state.embedding_service.model_name} is not loaded; check the worker log and restart "
            "the worker, or set AIONIS_ALLOW_MOCK_EMBEDDINGS=true for tests without a model"
        )
    return None


@asynccontextmanager
async def lifespan(app: FastAPI):
    if not _env("WORKER_SECRET") and not _secret_optional():
        raise RuntimeError(
            "AIONIS_WORKER_SECRET is required; set it to the same value on the worker and aionis-server, "
            "or set AIONIS_ALLOW_DEFAULT_AUTH=true for local development"
        )

    model_name = _env("EMBEDDING_MODEL", "all-MiniLM-L6-v2")
    neo4j_uri = _env("NEO4J_URI", "bolt://localhost:7687")
    neo4j_user = _env("NEO4J_USERNAME", "neo4j")
    neo4j_password = _env("NEO4J_PASSWORD", "password")

    logger.info("Loading embedding model: %s", model_name)
    state.embedding_service = RealEmbeddingService(model_name=model_name)

    logger.info("Initializing Neo4j knowledge service at %s", neo4j_uri)
    state.knowledge_service = AionisKnowledgeService(
        neo4j_uri=neo4j_uri,
        neo4j_user=neo4j_user,
        neo4j_password=neo4j_password,
    )
    state.neo4j_ready = await state.knowledge_service.initialize()
    if not state.neo4j_ready:
        state.neo4j_error = "Failed to initialize Neo4j knowledge service"
        logger.error(state.neo4j_error)
    else:
        state.neo4j_error = None
        logger.info("Aionis worker initialized successfully")

    try:
        yield
    finally:
        if state.knowledge_service is not None:
            await state.knowledge_service.close()


app = FastAPI(title="Aionis Python Worker", version="0.1.0", lifespan=lifespan)


@app.middleware("http")
async def require_worker_secret(request: Request, call_next):
    """Reject calls without the shared secret on every route except the health check."""
    # Use the path the router matches. request.url is rebuilt from the Host header, which callers control.
    if request.scope["path"] != "/health" and not _is_authorized(request.headers.get("Authorization", "")):
        return JSONResponse(status_code=401, content={"detail": "Invalid or missing worker secret"})
    return await call_next(request)


@app.get("/health")
async def health() -> JSONResponse:
    embedding_error = _embedding_error()
    if embedding_error:
        return JSONResponse(status_code=503, content={"status": "unhealthy", "error": embedding_error})
    if not state.neo4j_ready or state.knowledge_service is None:
        return JSONResponse(
            status_code=503,
            content={
                "status": "unhealthy",
                "error": state.neo4j_error or "knowledge service not initialized",
            },
        )
    return JSONResponse(
        status_code=200,
        content={
            "status": "healthy",
            "embedding_model": state.embedding_service.active_model,
            "neo4j_connected": True,
        },
    )


@app.post("/embed", response_model=EmbedResponse)
async def embed(req: EmbedRequest) -> EmbedResponse:
    embedding_error = _embedding_error()
    if embedding_error:
        raise HTTPException(status_code=503, detail=embedding_error)
    embeddings = await asyncio.get_running_loop().run_in_executor(
        _embedding_executor, state.embedding_service.generate_embeddings, req.texts
    )
    return EmbedResponse(embeddings=embeddings, model=state.embedding_service.active_model)


@app.post("/knowledge/add-episode")
async def add_episode(req: AddEpisodeRequest) -> Dict[str, Any]:
    if not state.neo4j_ready or state.knowledge_service is None:
        raise HTTPException(status_code=503, detail="Knowledge service not initialized")
    return await state.knowledge_service.add_episode(
        name=req.name,
        content=req.content,
        source_description=req.source_description,
        group_id=req.group_id,
        episode_type=req.episode_type or "text",
        agent_id=req.agent_id,
        message_uuids=req.message_uuids,
    )


@app.post("/knowledge/delete-messages")
async def delete_messages(req: DeleteMessagesRequest) -> Dict[str, Any]:
    if not state.neo4j_ready or state.knowledge_service is None:
        raise HTTPException(status_code=503, detail="Knowledge service not initialized")
    return await state.knowledge_service.delete_messages(
        group_id=req.group_id,
        agent_id=req.agent_id,
        message_uuids=req.message_uuids,
        source_description=req.source_description,
    )


@app.post("/knowledge/delete-group")
async def delete_group(req: DeleteGroupRequest) -> Dict[str, Any]:
    if not state.neo4j_ready or state.knowledge_service is None:
        raise HTTPException(status_code=503, detail="Knowledge service not initialized")
    await state.knowledge_service.delete_group(req.group_id)
    return {"deleted": True}


@app.post("/knowledge/search")
async def search_knowledge(req: SearchKnowledgeRequest) -> Dict[str, Any]:
    if not state.neo4j_ready or state.knowledge_service is None:
        raise HTTPException(status_code=503, detail="Knowledge service not initialized")
    return await state.knowledge_service.search(
        query=req.query,
        group_ids=req.group_ids,
        num_results=req.num_results,
    )


@app.post("/knowledge/episodes")
async def get_episodes(req: GetEpisodesRequest) -> Dict[str, Any]:
    if not state.neo4j_ready or state.knowledge_service is None:
        raise HTTPException(status_code=503, detail="Knowledge service not initialized")
    return await state.knowledge_service.get_episodes(
        group_ids=req.group_ids,
        last_n=req.last_n,
    )


if __name__ == "__main__":
    host = _env("WORKER_HOST", "127.0.0.1")
    port = int(_env("WORKER_PORT", "8091"))
    uvicorn.run(app, host=host, port=port)
