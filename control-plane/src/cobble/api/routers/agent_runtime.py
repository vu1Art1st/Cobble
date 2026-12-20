"""Same-origin proxy to the Cobble core native agent runtime.

Cobble core is the only writer of agent/session/turn/event/tool/evidence facts
(ADR-0034). This router forwards REST and SSE traffic to the local core API and
adds no business logic, no database writes, and no second copy of any fact.
"""

from __future__ import annotations

import os
from collections.abc import AsyncIterator

import httpx
from fastapi import APIRouter, Request
from fastapi.responses import Response, StreamingResponse

from cobble.errors import DependencyError

router = APIRouter(tags=["agent-runtime"])

_HOP_HEADERS = frozenset(
    {"host", "content-length", "connection", "transfer-encoding", "keep-alive", "upgrade"}
)
_PASS_RESPONSE_HEADERS = ("content-type", "content-disposition", "x-request-id")


def core_base_url() -> str:
    """Resolve the core agent API base URL (COBBLE_AGENT_CORE_URL)."""

    return os.environ.get("COBBLE_AGENT_CORE_URL", "http://127.0.0.1:8766").rstrip("/")


@router.api_route(
    "/api/v1/agent/{path:path}",
    methods=["GET", "POST", "PUT", "PATCH", "DELETE"],
    include_in_schema=False,
)
async def proxy_agent_runtime(path: str, request: Request) -> Response:
    """Forward one request to core; stream SSE responses without buffering."""

    target = f"{core_base_url()}/api/v1/agent/{path}"
    body = await request.body()
    headers = {
        key: value
        for key, value in request.headers.items()
        if key.lower() not in _HOP_HEADERS
    }
    # protect the local core hop from ambient HTTP(S)_PROXY settings
    client = httpx.AsyncClient(
        timeout=httpx.Timeout(connect=3.0, read=None, write=None, pool=None),
        trust_env=False,
    )
    try:
        upstream_request = client.build_request(
            request.method,
            target,
            params=request.query_params,
            content=body if body else None,
            headers=headers,
        )
        upstream = await client.send(upstream_request, stream=True)
    except httpx.HTTPError as exc:
        await client.aclose()
        raise DependencyError(
            code="agent.core_unavailable",
            message=(
                "Cobble core agent API is not reachable. Start it with "
                "./start.sh workbench (or ./start.sh workbench --with-core)."
            ),
            hint=str(exc),
            retryable=True,
        ) from exc

    content_type = upstream.headers.get("content-type", "")
    if content_type.startswith("text/event-stream"):
        async def stream() -> AsyncIterator[bytes]:
            try:
                async for chunk in upstream.aiter_raw():
                    yield chunk
            finally:
                await upstream.aclose()
                await client.aclose()

        return StreamingResponse(
            stream(),
            status_code=upstream.status_code,
            media_type="text/event-stream",
            headers={"Cache-Control": "no-store", "X-Accel-Buffering": "no"},
        )

    content = await upstream.aread()
    status_code = upstream.status_code
    response_headers = {
        key: value
        for key, value in upstream.headers.items()
        if key.lower() in _PASS_RESPONSE_HEADERS
    }
    await upstream.aclose()
    await client.aclose()
    response_headers["cache-control"] = "no-store"
    return Response(content=content, status_code=status_code, headers=response_headers)
