"""CairnRE error envelope and request correlation."""

import logging
from uuid import uuid4

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import BaseModel, ConfigDict
from starlette.exceptions import HTTPException as StarletteHTTPException
from starlette.middleware.base import RequestResponseEndpoint
from starlette.responses import Response

from cobble.errors import CairnError, ErrorCategory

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


def register_error_handling(app: FastAPI) -> None:
    """Register request IDs and domain exception mapping."""

    @app.middleware("http")
    async def request_id_middleware(
        request: Request,
        call_next: RequestResponseEndpoint,
    ) -> Response:
        request_id = _request_id(request.headers.get("x-request-id"))
        request.state.request_id = request_id
        response = await call_next(request)
        response.headers["x-request-id"] = request_id
        return response

    @app.exception_handler(CairnError)
    async def cairn_error_handler(request: Request, exc: CairnError) -> JSONResponse:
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
