"""Request gateway: Basic Auth, revocable session cookies, CSRF and headers.

The middleware order matters: ``register_error_handling`` is registered after
this module so it stays outermost and every refusal still carries a request id
and the standard error envelope.
"""

from __future__ import annotations

import hmac
from urllib.parse import urlsplit
from uuid import uuid4

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, PlainTextResponse
from starlette.middleware.base import RequestResponseEndpoint
from starlette.responses import Response

from cobble.auth.service import AuthError, AuthService

SESSION_COOKIE = "cobble_session"

# Only the endpoints required to reach the login screen are reachable without a
# session. Everything else under /api/ is protected, including the core Agent
# proxy and its SSE stream.
PUBLIC_API_PATHS = frozenset(
    {
        "/api/v1/health",
        "/api/v1/auth/status",
        "/api/v1/auth/init",
        "/api/v1/auth/login",
        "/api/v1/auth/logout",
    }
)
# Login/setup happen before a session (and CSRF token) exists.
CSRF_EXEMPT_PATHS = frozenset({"/api/v1/auth/init", "/api/v1/auth/login"})
UNSAFE_METHODS = frozenset({"POST", "PUT", "PATCH", "DELETE"})
# Legacy BFF configuration surfaces kept for old tasks/reports only. The core
# owns the live MCP/Agent configuration; these routes are deprecated and removed
# in the phase-5 cleanup.
LEGACY_DEPRECATED_PREFIXES = (
    "/api/v1/workbench/mcp-servers",
    "/api/v1/workbench/mcp-tools",
    "/api/v1/workbench/agent-profiles",
)

CONTENT_SECURITY_POLICY = (
    "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; "
    "script-src 'self' 'unsafe-inline'; connect-src 'self'; font-src 'self' data:; "
    "object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
)


def _request_id(request: Request) -> str:
    value = getattr(request.state, "request_id", None)
    if isinstance(value, str) and value:
        return value
    return f"req_{uuid4().hex}"


def auth_error_response(
    request: Request,
    *,
    status_code: int,
    code: str,
    message: str,
    hint: str | None = None,
    headers: dict[str, str] | None = None,
) -> JSONResponse:
    request_id = _request_id(request)
    request.state.request_id = request_id
    return JSONResponse(
        status_code=status_code,
        content={
            "ok": False,
            "error": {
                "code": code,
                "category": "auth",
                "message": message,
                "hint": hint,
                "retryable": False,
                "failoverable": False,
                "request_id": request_id,
            },
        },
        headers={"x-request-id": request_id, **(headers or {})},
    )


def _same_origin(request: Request) -> bool:
    origin = request.headers.get("origin")
    if not origin:
        return True
    try:
        parsed = urlsplit(origin)
    except ValueError:
        return False
    host = request.headers.get("host", "")
    if not host:
        return True
    return parsed.netloc.lower() == host.lower()


def _security_headers(response: Response) -> None:
    response.headers.setdefault("X-Content-Type-Options", "nosniff")
    response.headers.setdefault("X-Frame-Options", "DENY")
    response.headers.setdefault("Referrer-Policy", "no-referrer")
    response.headers.setdefault("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
    response.headers.setdefault("Cross-Origin-Opener-Policy", "same-origin")
    response.headers.setdefault("Content-Security-Policy", CONTENT_SECURITY_POLICY)


def install_security_gateway(app: FastAPI, auth: AuthService) -> None:
    """Install Basic Auth, session gate, CSRF validation and security headers."""

    @app.middleware("http")
    async def security_gateway(
        request: Request, call_next: RequestResponseEndpoint
    ) -> Response:
        path = request.url.path
        is_api = path.startswith("/api/")

        # 1. Optional HTTP Basic Auth covers static shell and API alike.
        authorization = request.headers.get("authorization")
        if not auth.basic_authorized(authorization):
            challenge = {"WWW-Authenticate": 'Basic realm="Cobble", charset="UTF-8"'}
            if is_api:
                return auth_error_response(
                    request,
                    status_code=401,
                    code="auth.basic_required",
                    message="需要 HTTP Basic Auth 凭据",
                    hint="Provide the configured Basic Auth username and password.",
                    headers=challenge,
                )
            plain: Response = PlainTextResponse(
                "Authentication required", status_code=401, headers=challenge
            )
            _security_headers(plain)
            return plain

        # 2. Same-origin check for every state-changing API call.
        if is_api and request.method.upper() in UNSAFE_METHODS and not _same_origin(request):
            rejected: Response = auth_error_response(
                request,
                status_code=403,
                code="auth.origin_mismatch",
                message="请求来源与当前站点不一致",
            )
            _security_headers(rejected)
            return rejected

        # 3. Session resolution for API calls.
        user = None
        session = None
        if is_api:
            token = request.cookies.get(SESSION_COOKIE)
            resolved = auth.authenticate(token) if token else None
            if resolved is not None:
                user = resolved.user
                session = resolved.session
            protected = path not in PUBLIC_API_PATHS and not path.startswith("/api/v1/legal/")
            if protected and not auth.disabled and resolved is None:
                unauthorized: Response = auth_error_response(
                    request,
                    status_code=401,
                    code="auth.unauthenticated",
                    message="尚未登录或会话已过期",
                    hint="Sign in at /#login and retry.",
                )
                _security_headers(unauthorized)
                return unauthorized
            if (
                resolved is not None
                and request.method.upper() in UNSAFE_METHODS
                and path not in CSRF_EXEMPT_PATHS
            ):
                supplied = request.headers.get("x-csrf-token", "")
                if not supplied or not hmac.compare_digest(supplied, resolved.session.csrf_token):
                    csrf_rejected: Response = auth_error_response(
                        request,
                        status_code=403,
                        code="auth.csrf_invalid",
                        message="CSRF 校验失败，请刷新页面后重试",
                    )
                    _security_headers(csrf_rejected)
                    return csrf_rejected
            request.state.auth_user = user
            request.state.auth_session = session

        try:
            response = await call_next(request)
        except AuthError:
            raise
        if any(path.startswith(prefix) for prefix in LEGACY_DEPRECATED_PREFIXES):
            response.headers.setdefault("Deprecation", "true")
            response.headers.setdefault("Sunset", "Wed, 30 Jun 2027 00:00:00 GMT")
            response.headers.setdefault(
                "Warning", '299 - "Cobble legacy BFF API; use the core /api/v1/agent API"'
            )
        _security_headers(response)
        if is_api:
            response.headers.setdefault("Cache-Control", "no-store")
        return response
