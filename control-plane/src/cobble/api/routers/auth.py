"""BFF security-domain routes: setup, login, logout, password change, Basic Auth.

The login/status/init routes are reachable before authentication. Everything
else requires a live server-side session; writes require the session CSRF token
(validated in the gateway middleware) and incrementally audit-free account
changes are logged without secrets.
"""

from __future__ import annotations

import hashlib
import logging
import os
from pathlib import Path

from fastapi import APIRouter, Request, Response
from pydantic import BaseModel, ConfigDict, Field

from cobble.auth.middleware import SESSION_COOKIE
from cobble.auth.service import AuthError, AuthService, AuthResult
from cobble.storage.auth import AuthSession, AuthUser

_LOGGER = logging.getLogger(__name__)

router = APIRouter(prefix="/api/v1/auth", tags=["auth"])
legal_router = APIRouter(prefix="/api/v1/legal", tags=["legal"])


class InitRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    username: str | None = Field(default=None, max_length=64)
    password: str = Field(min_length=8, max_length=256)
    terms_accepted: bool = False


class LoginRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    username: str = Field(min_length=1, max_length=64)
    password: str = Field(min_length=1, max_length=256)
    terms_accepted: bool | None = None


class ChangePasswordRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    current_password: str = Field(min_length=1, max_length=256)
    new_password: str = Field(min_length=8, max_length=256)


class BasicAuthRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    enabled: bool
    username: str = Field(default="", max_length=64)
    password: str | None = Field(default=None, max_length=256)


def _auth(request: Request) -> AuthService:
    service: AuthService = request.app.state.auth_service
    return service


def _client_ip(request: Request) -> str:
    client = request.client
    return client.host if client is not None else ""


def _user_agent(request: Request) -> str:
    return request.headers.get("user-agent", "")


def _is_secure(request: Request) -> bool:
    if request.url.scheme == "https":
        return True
    forwarded = request.headers.get("x-forwarded-proto", "")
    return forwarded.split(",")[0].strip().lower() == "https"


def _set_session_cookie(request: Request, response: Response, result: AuthResult) -> None:
    response.set_cookie(
        SESSION_COOKIE,
        result.token,
        max_age=_auth(request).absolute_ttl,
        httponly=True,
        samesite="lax",
        secure=_is_secure(request),
        path="/",
    )


def _clear_session_cookie(request: Request, response: Response) -> None:
    response.delete_cookie(
        SESSION_COOKIE,
        path="/",
        secure=_is_secure(request),
        httponly=True,
        samesite="lax",
    )


def _session_view(session: AuthSession) -> dict[str, object]:
    return {
        "id": session.id,
        "created_at": session.created_at,
        "last_seen_at": session.last_seen_at,
        "idle_expires_at": session.idle_expires_at,
        "absolute_expires_at": session.absolute_expires_at,
        "ip": session.ip,
        "user_agent": session.user_agent,
    }


def _result_payload(result: AuthResult) -> dict[str, object]:
    return {
        "authenticated": True,
        "username": result.user.username,
        "csrf_token": result.session.csrf_token,
        "session": _session_view(result.session),
    }


def _require_session(request: Request) -> tuple[AuthUser, AuthSession]:
    user: AuthUser | None = getattr(request.state, "auth_user", None)
    session: AuthSession | None = getattr(request.state, "auth_session", None)
    if user is None or session is None:
        raise AuthError(
            "auth.unauthenticated",
            "需要登录会话才能执行此操作",
            http_status=401,
        )
    return user, session


def _terms_version() -> str:
    path = _legal_root() / "docs" / "legal" / "TERMS_OF_USE.md"
    try:
        digest = hashlib.sha256(path.read_bytes()).hexdigest()[:12]
    except OSError:
        digest = "unavailable"
    return digest


def _legal_root() -> Path:
    current = Path(__file__).resolve()
    for parent in current.parents:
        if (parent / "docs" / "legal").is_dir():
            return parent
    return current.parents[4]


@router.get("/status")
async def auth_status(request: Request) -> dict[str, object]:
    service = _auth(request)
    token = request.cookies.get(SESSION_COOKIE)
    resolved = service.authenticate(token) if token else None
    gateway = service.gateway()
    authenticated = resolved is not None or service.disabled
    username = (
        resolved.user.username
        if resolved is not None
        else ("local-admin" if service.disabled else None)
    )
    return {
        "initialized": service.initialized(),
        "authenticated": authenticated,
        "username": username,
        "auth_disabled": service.disabled,
        "basic_auth_enabled": gateway.enabled,
        "basic_auth_username": gateway.username if gateway.enabled else "",
        "version": str(getattr(request.app.state, "app_version", "0.1.0")),
        "build_id": str(getattr(request.app.state, "build_id", "dev")),
        "terms_version": _terms_version(),
        "csrf_token": resolved.session.csrf_token if resolved is not None else None,
        "session": _session_view(resolved.session) if resolved is not None else None,
    }


@router.post("/init")
async def auth_init(
    payload: InitRequest, request: Request, response: Response
) -> dict[str, object]:
    service = _auth(request)
    if not payload.terms_accepted:
        raise AuthError(
            "auth.terms_required",
            "首次初始化前需要阅读并同意 Cobble 使用条款",
            http_status=400,
        )
    result = service.setup(
        username=payload.username or service.default_username(),
        password=payload.password,
        ip=_client_ip(request),
        user_agent=_user_agent(request),
    )
    _set_session_cookie(request, response, result)
    _LOGGER.info("auth: initialized local account %s", result.user.username)
    return _result_payload(result)


@router.post("/login")
async def auth_login(
    payload: LoginRequest, request: Request, response: Response
) -> dict[str, object]:
    service = _auth(request)
    result = service.login(
        username=payload.username,
        password=payload.password,
        ip=_client_ip(request),
        user_agent=_user_agent(request),
    )
    _set_session_cookie(request, response, result)
    return _result_payload(result)


@router.post("/logout")
async def auth_logout(request: Request, response: Response) -> dict[str, object]:
    service = _auth(request)
    token = request.cookies.get(SESSION_COOKIE)
    service.logout(token)
    _clear_session_cookie(request, response)
    return {"ok": True}


@router.post("/change-password")
async def auth_change_password(
    payload: ChangePasswordRequest, request: Request, response: Response
) -> dict[str, object]:
    user, session = _require_session(request)
    service = _auth(request)
    result = service.change_password(
        user=user,
        current_session=session,
        current_password=payload.current_password,
        new_password=payload.new_password,
        ip=_client_ip(request),
        user_agent=_user_agent(request),
    )
    _set_session_cookie(request, response, result)
    _LOGGER.info("auth: password changed for %s; all previous sessions revoked", user.username)
    return _result_payload(result)


@router.get("/sessions")
async def auth_sessions(request: Request) -> dict[str, object]:
    user, session = _require_session(request)
    items = _auth(request).list_sessions(user)
    return {
        "sessions": [
            {**_session_view(item), "current": item.id == session.id, "revoked": item.revoked_at != 0}
            for item in items
        ]
    }


@router.delete("/sessions/{session_id}")
async def auth_revoke_session(session_id: str, request: Request) -> dict[str, object]:
    user, _ = _require_session(request)
    _auth(request).revoke_session(user, session_id)
    return {"ok": True}


@router.post("/sessions/revoke-others")
async def auth_revoke_other_sessions(request: Request) -> dict[str, object]:
    user, session = _require_session(request)
    _auth(request).revoke_other_sessions(user, session)
    _LOGGER.info("auth: revoked other sessions for %s", user.username)
    return {"ok": True}


@router.post("/sessions/revoke-all")
async def auth_revoke_all_sessions(request: Request, response: Response) -> dict[str, object]:
    user, _ = _require_session(request)
    _auth(request).revoke_all_sessions(user)
    _clear_session_cookie(request, response)
    _LOGGER.info("auth: revoked all sessions for %s", user.username)
    return {"ok": True}


@router.get("/basic")
async def auth_basic_get(request: Request) -> dict[str, object]:
    _require_session(request)
    config = _auth(request).gateway()
    return {
        "enabled": config.enabled,
        "username": config.username,
        "password_set": bool(config.password_hash),
        "updated_at": config.updated_at,
    }


@router.put("/basic")
async def auth_basic_put(payload: BasicAuthRequest, request: Request) -> dict[str, object]:
    _require_session(request)
    config = _auth(request).configure_basic(
        enabled=payload.enabled,
        username=payload.username,
        password=payload.password,
    )
    _LOGGER.info(
        "auth: basic gateway %s for user %s", "enabled" if config.enabled else "disabled",
        config.username or "-",
    )
    return {
        "enabled": config.enabled,
        "username": config.username,
        "password_set": bool(config.password_hash),
        "updated_at": config.updated_at,
    }


def _read_text(path: Path, *, limit: int = 400_000) -> str | None:
    try:
        data = path.read_text(encoding="utf-8")
    except OSError:
        return None
    return data[:limit]


def _terms_document() -> tuple[str, str | None]:
    root = _legal_root()
    final = root / "docs" / "legal" / "TERMS_OF_USE.md"
    draft = root / "docs" / "legal" / "TERMS_OF_USE_DRAFT.md"
    path = final if final.is_file() else draft
    return path.name, _read_text(path)


@legal_router.get("/terms")
async def legal_terms() -> dict[str, object]:
    name, content = _terms_document()
    return {
        "version": _terms_version(),
        "document": name,
        "markdown": content or "",
        "source_url": os.environ.get("COBBLE_SOURCE_URL", ""),
    }


@legal_router.get("/manifest")
async def legal_manifest(request: Request) -> dict[str, object]:
    root = _legal_root()
    documents: list[dict[str, object]] = []
    for key, title, relative in (
        ("terms", "使用条款", str((root / "docs" / "legal" / "TERMS_OF_USE.md").relative_to(root))),
        ("license", "AGPL-3.0 许可证", "LICENSE"),
        ("notice", "NOTICE / 版权与来源声明", "NOTICE"),
        ("third_party", "第三方组件声明", "docs/THIRD_PARTY_NOTICES.md"),
        ("provenance", "来源与复用记录", "docs/licensing/provenance.md"),
        ("brand", "品牌与素材规则", "docs/legal/BRAND_AND_ASSETS.md"),
    ):
        path = root / relative
        if key == "terms":
            actual_name, text = _terms_document()
            documents.append(
                {
                    "key": key,
                    "title": title,
                    "path": f"docs/legal/{actual_name}",
                    "markdown": text or "",
                    "available": text is not None,
                }
            )
            continue
        text = _read_text(path)
        documents.append(
            {
                "key": key,
                "title": title,
                "path": relative,
                "markdown": text or "",
                "available": text is not None,
            }
        )
    return {
        "license": "AGPL-3.0",
        "source_url": os.environ.get("COBBLE_SOURCE_URL", ""),
        "version": str(getattr(request.app.state, "app_version", "0.1.0")),
        "build_id": str(getattr(request.app.state, "build_id", "dev")),
        "documents": documents,
    }
