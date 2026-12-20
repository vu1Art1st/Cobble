"""Cobble error envelope and request correlation."""

import asyncio
import logging
from uuid import uuid4

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import BaseModel, ConfigDict
from starlette.exceptions import HTTPException as StarletteHTTPException
from starlette.middleware.base import RequestResponseEndpoint
from starlette.responses import Response

from cobble.api import compat
from cobble.components.idempotency import IdempotencyRecord, IdempotencyService
from cobble.errors import CobbleError, ConflictError, ErrorCategory, InvalidRequestError

_LOGGER = logging.getLogger(__name__)


class ErrorDetail(BaseModel):
    """Safe error detail returned to local clients."""

    model_config = ConfigDict(extra="forbid")

    code: str
    category: ErrorCategory
    message: str
    hint: str | None = None
    retryable: bool
    failoverable: bool
    request_id: str


class ErrorResponse(BaseModel):
    """Top-level error response."""

    model_config = ConfigDict(extra="forbid")

    ok: bool
    error: ErrorDetail


def register_error_handling(
    app: FastAPI,
    *,
    idempotency: IdempotencyService | None = None,
    require_for_legacy: bool = True,
) -> None:
    """Register request IDs and domain exception mapping."""

    @app.middleware("http")
    async def request_id_middleware(
        request: Request,
        call_next: RequestResponseEndpoint,
    ) -> Response:
        request_id = _request_id(request.headers.get("x-request-id"))
        request.state.request_id = request_id
        decision = compat.decide(
            request.method,
            request.url.path,
            require_for_legacy=require_for_legacy,
        )
        # A caller who volunteers a key on an exempt mutation still gets replay
        # protection; only the requirement is waived, never the mechanism.
        key_supplied = request.headers.get(
            "idempotency-key"
        ) is not None and request.method.upper() in {"POST", "PUT", "PATCH", "DELETE"}
        if idempotency is not None and (decision.required or key_supplied):
            response = await _idempotent_call(
                request=request,
                call_next=call_next,
                idempotency=idempotency,
                request_id=request_id,
            )
        else:
            response = await call_next(request)
        response.headers["x-request-id"] = request_id
        # Compatibility signalling belongs on every response from a legacy route,
        # including the ones that failed, so a caller sees the removal date.
        for name, value in compat.deprecation_headers(decision).items():
            response.headers[name] = value
        return response

    @app.exception_handler(CobbleError)
    async def cobble_error_handler(request: Request, exc: CobbleError) -> JSONResponse:
        request_id = str(getattr(request.state, "request_id", _request_id(None)))
        return _error_response(
            status_code=exc.http_status,
            request_id=request_id,
            code=exc.code,
            category=exc.category,
            message=exc.message,
            hint=exc.hint,
            retryable=exc.retryable,
            failoverable=exc.failoverable,
        )

    @app.exception_handler(RequestValidationError)
    async def validation_error_handler(
        request: Request,
        exc: RequestValidationError,
    ) -> JSONResponse:
        del exc
        request_id = str(getattr(request.state, "request_id", _request_id(None)))
        return _error_response(
            status_code=422,
            request_id=request_id,
            code="request.validation_failed",
            category=ErrorCategory.invalid_request,
            message="Request validation failed",
            hint="Check required fields and field types",
            retryable=False,
            failoverable=False,
        )

    @app.exception_handler(StarletteHTTPException)
    async def http_error_handler(
        request: Request,
        exc: StarletteHTTPException,
    ) -> JSONResponse:
        request_id = str(getattr(request.state, "request_id", _request_id(None)))
        is_not_found = exc.status_code == 404
        is_server_error = exc.status_code >= 500
        return _error_response(
            status_code=exc.status_code,
            request_id=request_id,
            code="http.not_found" if is_not_found else "http.request_failed",
            category=(
                ErrorCategory.not_found
                if is_not_found
                else ErrorCategory.internal
                if is_server_error
                else ErrorCategory.invalid_request
            ),
            message="Resource was not found" if is_not_found else "Request could not be completed",
            hint=None,
            retryable=False,
            failoverable=False,
        )

    @app.exception_handler(Exception)
    async def unhandled_error_handler(request: Request, exc: Exception) -> JSONResponse:
        request_id = str(getattr(request.state, "request_id", _request_id(None)))
        _LOGGER.exception("Unhandled API exception request_id=%s", request_id, exc_info=exc)
        return _error_response(
            status_code=500,
            request_id=request_id,
            code="internal.unhandled",
            category=ErrorCategory.internal,
            message="Internal error",
            hint=None,
            retryable=False,
            failoverable=False,
        )


def _error_response(
    *,
    status_code: int,
    request_id: str,
    code: str,
    category: ErrorCategory,
    message: str,
    hint: str | None,
    retryable: bool,
    failoverable: bool,
) -> JSONResponse:
    payload = ErrorResponse(
        ok=False,
        error=ErrorDetail(
            code=code,
            category=category,
            message=message,
            hint=hint,
            retryable=retryable,
            failoverable=failoverable,
            request_id=request_id,
        ),
    )
    return JSONResponse(
        status_code=status_code,
        content=payload.model_dump(mode="json"),
    )


def _request_id(candidate: str | None) -> str:
    normalized = candidate.replace("-", "").replace("_", "").replace(".", "") if candidate else ""
    if candidate and len(candidate) <= 128 and normalized.isalnum():
        return candidate
    return f"req_{uuid4().hex}"


async def _idempotent_call(
    *,
    request: Request,
    call_next: RequestResponseEndpoint,
    idempotency: IdempotencyService,
    request_id: str,
) -> Response:
    key = request.headers.get("idempotency-key")
    if key is None:
        return _error_response(
            status_code=400,
            request_id=request_id,
            code="idempotency.key_required",
            category=ErrorCategory.invalid_request,
            message="Idempotency-Key is required for Workbench mutations",
            hint="Retry with a stable UUID or opaque key",
            retryable=False,
            failoverable=False,
        )
    body = await request.body()
    principal = _principal(request.headers.get("x-principal"))
    method = request.method.upper()
    route = request.url.path
    try:
        claim = await asyncio.to_thread(
            idempotency.begin,
            principal=principal,
            method=method,
            route=route,
            key=key,
            request_body=body,
        )
    except CobbleError as exc:
        return _cobble_response(request_id, exc)
    record = claim.record
    if record is None:
        return _cobble_response(
            request_id,
            InvalidRequestError(
                code="idempotency.reservation_missing",
                message="Idempotency reservation is unavailable",
            ),
        )
    if claim.outcome == "replay":
        return _replay_response(record)
    if claim.outcome == "in_progress":
        record = await _wait_for_idempotency(
            idempotency=idempotency,
            principal=principal,
            method=method,
            route=route,
            key=key,
        )
        if record is None:
            return _cobble_response(
                request_id,
                ConflictError(
                    code="idempotency.in_progress",
                    message="An identical request is still in progress",
                ),
            )
        return _replay_response(record)
    try:
        response = await call_next(request)
    except BaseException:
        await asyncio.to_thread(idempotency.release, record_id=record.id)
        raise
    response_body, replay_response = await _buffer_response(response)
    snapshot_headers = _snapshot_headers(response.headers)
    await asyncio.to_thread(
        idempotency.complete,
        record_id=record.id,
        status_code=response.status_code,
        headers=snapshot_headers,
        body=response_body,
    )
    return replay_response


async def _wait_for_idempotency(
    *,
    idempotency: IdempotencyService,
    principal: str,
    method: str,
    route: str,
    key: str,
) -> IdempotencyRecord | None:
    for _ in range(600):
        await asyncio.sleep(0.05)
        record = await asyncio.to_thread(
            idempotency.get,
            principal=principal,
            method=method,
            route=route,
            key=key,
        )
        if record is None:
            return None
        if record.state == "completed":
            return record
    return None


async def _buffer_response(response: Response) -> tuple[bytes, Response]:
    body_iterator = getattr(response, "body_iterator", None)
    if body_iterator is None:
        body = bytes(getattr(response, "body", b""))
    else:
        chunks = [bytes(chunk) async for chunk in body_iterator if isinstance(chunk, bytes)]
        body = b"".join(chunks)
    headers = _snapshot_headers(response.headers)
    buffered = Response(
        content=body,
        status_code=response.status_code,
        headers=headers,
        background=response.background,
    )
    return body, buffered


def _snapshot_headers(headers: object) -> dict[str, str]:
    source = getattr(headers, "items", None)
    if not callable(source):
        return {}
    allowed = {
        "content-type", "location", "etag", "last-modified",
        # Security and compatibility headers must survive idempotency buffering
        # and replay; otherwise replays would lose CSP/CSRF-related protections.
        "x-content-type-options", "x-frame-options", "referrer-policy",
        "permissions-policy", "cross-origin-opener-policy",
        "content-security-policy", "cache-control", "www-authenticate",
        "deprecation", "sunset", "warning",
    }
    return {str(key): str(value) for key, value in source() if str(key).lower() in allowed}


def _replay_response(record: IdempotencyRecord) -> Response:
    if record.response_status is None or record.response_body is None:
        raise RuntimeError("completed idempotency record is incomplete")
    headers = dict(record.response_headers)
    headers["idempotency-replayed"] = "true"
    return Response(
        content=record.response_body,
        status_code=record.response_status,
        headers=headers,
    )


def _cobble_response(request_id: str, exc: CobbleError) -> JSONResponse:
    return _error_response(
        status_code=exc.http_status,
        request_id=request_id,
        code=exc.code,
        category=exc.category,
        message=exc.message,
        hint=exc.hint,
        retryable=exc.retryable,
        failoverable=exc.failoverable,
    )


def _requires_idempotency(request: Request, *, require_for_legacy: bool) -> bool:
    """Report whether this request must carry an Idempotency-Key."""

    return compat.decide(
        request.method,
        request.url.path,
        require_for_legacy=require_for_legacy,
    ).required


def _principal(value: str | None) -> str:
    if value is None:
        return "local_operator"
    normalized = value.strip()
    if not normalized or len(normalized) > 128:
        return "local_operator"
    return normalized
