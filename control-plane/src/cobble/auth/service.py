"""Authentication business logic for the workbench BFF.

Sessions are opaque random tokens stored hashed server-side and delivered in an
HttpOnly cookie. Login, setup, logout, password change, rate limiting and the
optional HTTP Basic gateway all live here so routes and middleware share one
implementation.
"""

from __future__ import annotations

import base64
import hmac
import os
import re
import secrets
import time
from collections.abc import Callable
from dataclasses import dataclass
from hashlib import sha256

from cobble.auth.passwords import (
    PasswordPolicyError,
    dummy_verify,
    hash_password,
    validate_password,
    verify_password,
)
from cobble.errors import CobbleError, ErrorCategory
from cobble.storage.auth import (
    AlreadyInitializedError,
    AuthRepository,
    AuthSession,
    AuthUser,
    BasicGatewayConfig,
)

USERNAME_PATTERN = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")


class AuthError(CobbleError):
    """A security-domain refusal with a stable wire code."""

    def __init__(
        self,
        code: str,
        message: str,
        *,
        http_status: int = 401,
        hint: str | None = None,
        retryable: bool = False,
    ) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.auth,
            message=message,
            http_status=http_status,
            hint=hint,
            retryable=retryable,
        )


@dataclass(frozen=True, slots=True)
class AuthResult:
    user: AuthUser
    session: AuthSession
    token: str


@dataclass(frozen=True, slots=True)
class ResolvedSession:
    user: AuthUser
    session: AuthSession


class AuthService:
    """Single authority for BFF users and sessions."""

    def __init__(
        self,
        repository: AuthRepository,
        *,
        disabled: bool = False,
        idle_seconds: int = 12 * 3600,
        absolute_seconds: int = 7 * 24 * 3600,
        max_failures: int = 5,
        failure_window_seconds: int = 15 * 60,
        max_ip_failures: int = 30,
        now: Callable[[], float] = time.time,
    ) -> None:
        self._repository = repository
        self.disabled = disabled
        self._idle_seconds = max(60, idle_seconds)
        self._absolute_seconds = max(self._idle_seconds, absolute_seconds)
        self._max_failures = max(1, max_failures)
        self._failure_window_seconds = max(1, failure_window_seconds)
        self._max_ip_failures = max(self._max_failures, max_ip_failures)
        self._now = now

    @property
    def idle_ttl(self) -> int:
        return self._idle_seconds

    @property
    def absolute_ttl(self) -> int:
        return self._absolute_seconds

    # ---- helpers ----

    def _timestamp(self) -> int:
        return int(self._now())

    def _token_hash(self, token: str) -> str:
        return sha256(token.encode("utf-8")).hexdigest()

    def _new_session(self, user: AuthUser, *, ip: str, user_agent: str) -> AuthResult:
        now = self._timestamp()
        token = secrets.token_urlsafe(32)
        session = self._repository.create_session(
            session_id=f"ses_{secrets.token_hex(12)}",
            user_id=user.id,
            token_hash=self._token_hash(token),
            csrf_token=secrets.token_urlsafe(24),
            created_at=now,
            idle_expires_at=now + self._idle_seconds,
            absolute_expires_at=now + self._absolute_seconds,
            ip=ip,
            user_agent=user_agent,
        )
        return AuthResult(user=user, session=session, token=token)

    # ---- status ----

    def initialized(self) -> bool:
        return self._repository.user_count() > 0

    def default_username(self) -> str:
        return os.environ.get("COBBLE_AUTH_USERNAME", "").strip() or "admin"

    # ---- setup / login / logout ----

    def setup(
        self,
        *,
        username: str,
        password: str,
        ip: str,
        user_agent: str,
    ) -> AuthResult:
        """Initialize the first account; refuses once a user exists."""

        username = username.strip()
        if not username:
            username = self.default_username()
        if USERNAME_PATTERN.match(username) is None:
            raise AuthError(
                "auth.invalid_username",
                "用户名只能包含字母、数字、下划线、点和连字符（1–64 个字符）",
                http_status=400,
            )
        try:
            validate_password(password)
        except PasswordPolicyError as exc:
            raise AuthError("auth.weak_password", str(exc), http_status=400) from exc
        password_hash, salt, params = hash_password(password)
        try:
            user = self._repository.init_first_user(
                user_id=f"usr_{secrets.token_hex(12)}",
                username=username,
                password_hash=password_hash,
                password_salt=salt,
                password_params=params,
                now=self._timestamp(),
                terms_accepted_at=self._timestamp(),
            )
        except AlreadyInitializedError as exc:
            raise AuthError(
                "auth.already_initialized",
                "系统已完成初始化，请直接登录",
                http_status=409,
            ) from exc
        return self._new_session(user, ip=ip, user_agent=user_agent)

    def login(
        self,
        *,
        username: str,
        password: str,
        ip: str,
        user_agent: str,
    ) -> AuthResult:
        username = username.strip()
        now = self._timestamp()
        if not username or not password:
            raise AuthError("auth.invalid_credentials", "用户名或密码不正确")
        self._check_rate_limit(username=username, ip=ip, now=now)
        user = self._repository.get_user_by_username(username)
        if user is None:
            dummy_verify(password)
            self._repository.record_login_attempt(
                username=username, ip=ip, success=False, now=now
            )
            raise AuthError("auth.invalid_credentials", "用户名或密码不正确")
        if not verify_password(
            password,
            password_hash=user.password_hash,
            salt_hex=user.password_salt,
            params_json=user.password_params,
        ):
            self._repository.record_login_attempt(
                username=username, ip=ip, success=False, now=now
            )
            raise AuthError("auth.invalid_credentials", "用户名或密码不正确")
        self._repository.record_login_attempt(username=username, ip=ip, success=True, now=now)
        return self._new_session(user, ip=ip, user_agent=user_agent)

    def _check_rate_limit(self, *, username: str, ip: str, now: int) -> None:
        pair, total = self._repository.recent_failures(
            username=username,
            ip=ip,
            since=now - self._failure_window_seconds,
        )
        if pair >= self._max_failures or total >= self._max_ip_failures:
            raise AuthError(
                "auth.rate_limited",
                "登录失败次数过多，请稍后再试",
                http_status=429,
                hint="Too many failed login attempts; wait for the lockout window to pass.",
                retryable=True,
            )

    def logout(self, token: str | None) -> None:
        if not token:
            return
        session = self._repository.get_session_by_token_hash(self._token_hash(token))
        if session is not None and session.revoked_at == 0:
            self._repository.revoke_session(session.id, now=self._timestamp())

    def authenticate(self, token: str | None) -> ResolvedSession | None:
        """Resolve a cookie token into a live session, enforcing idle/absolute TTLs."""

        if not token:
            return None
        session = self._repository.get_session_by_token_hash(self._token_hash(token))
        if session is None or session.revoked_at != 0:
            return None
        now = self._timestamp()
        if now >= session.absolute_expires_at or now >= session.idle_expires_at:
            self._repository.revoke_session(session.id, now=now)
            return None
        user = self._repository.get_user(session.user_id)
        if user is None:
            return None
        # Slide the idle window at most once every 30 seconds to avoid a write on
        # every poll/SSE request.
        if now - session.last_seen_at >= 30:
            new_idle = min(now + self._idle_seconds, session.absolute_expires_at)
            self._repository.touch_session(
                session.id, last_seen_at=now, idle_expires_at=new_idle
            )
            refreshed = self._repository.get_session_by_id(session.id)
            if refreshed is not None:
                session = refreshed
        return ResolvedSession(user=user, session=session)

    # ---- password change / sessions ----

    def change_password(
        self,
        *,
        user: AuthUser,
        current_session: AuthSession,
        current_password: str,
        new_password: str,
        ip: str,
        user_agent: str,
    ) -> AuthResult:
        if not verify_password(
            current_password,
            password_hash=user.password_hash,
            salt_hex=user.password_salt,
            params_json=user.password_params,
        ):
            raise AuthError("auth.invalid_credentials", "当前密码不正确")
        if new_password == current_password:
            raise AuthError(
                "auth.password_unchanged",
                "新密码不能与当前密码相同",
                http_status=400,
            )
        try:
            validate_password(new_password)
        except PasswordPolicyError as exc:
            raise AuthError("auth.weak_password", str(exc), http_status=400) from exc
        password_hash, salt, params = hash_password(new_password)
        now = self._timestamp()
        self._repository.set_password(
            user.id,
            password_hash=password_hash,
            password_salt=salt,
            password_params=params,
            now=now,
        )
        # Every existing session (including the caller's) is revoked.
        self._repository.revoke_all_sessions(user.id, now=now)
        refreshed = self._repository.get_user(user.id)
        if refreshed is None:
            raise AuthError("auth.session_invalid", "账号不存在", http_status=401)
        del current_session
        return self._new_session(refreshed, ip=ip, user_agent=user_agent)

    def list_sessions(self, user: AuthUser) -> list[AuthSession]:
        return self._repository.list_sessions(user.id)

    def revoke_session(self, user: AuthUser, session_id: str) -> None:
        session = self._repository.get_session_by_id(session_id)
        if session is None or session.user_id != user.id:
            raise AuthError("auth.session_not_found", "会话不存在", http_status=404)
        self._repository.revoke_session(session.id, now=self._timestamp())

    def revoke_other_sessions(self, user: AuthUser, current_session: AuthSession) -> None:
        """Revoke every live session of this user except the caller's."""

        self._repository.revoke_other_sessions(
            user.id, current_session.id, now=self._timestamp()
        )

    def revoke_all_sessions(self, user: AuthUser) -> None:
        """Revoke every live session including the caller's."""

        self._repository.revoke_all_sessions(user.id, now=self._timestamp())

    # ---- optional Basic Auth gateway ----

    def gateway(self) -> BasicGatewayConfig:
        return self._repository.gateway()

    def basic_enabled(self) -> bool:
        return self._repository.gateway().enabled

    def configure_basic(
        self,
        *,
        enabled: bool,
        username: str,
        password: str | None,
    ) -> BasicGatewayConfig:
        """Enable/disable the optional HTTP Basic gateway.

        Disabling keeps the stored credentials. Enabling requires a username and
        either a new password or previously stored credentials.
        """

        current = self._repository.gateway()
        username = username.strip() or current.username
        password = password if password is not None else ""
        if enabled:
            if USERNAME_PATTERN.match(username) is None:
                raise AuthError(
                    "auth.invalid_username",
                    "Basic Auth 用户名只能包含字母、数字、下划线、点和连字符",
                    http_status=400,
                )
            if password:
                try:
                    validate_password(password)
                except PasswordPolicyError as exc:
                    raise AuthError("auth.weak_password", str(exc), http_status=400) from exc
                password_hash, salt, params = hash_password(password)
            elif current.password_hash:
                password_hash = current.password_hash
                salt = current.password_salt
                params = current.password_params
            else:
                raise AuthError(
                    "auth.weak_password",
                    "启用 Basic Auth 需要设置密码（至少 8 位）",
                    http_status=400,
                )
            self._repository.set_gateway(
                enabled=True,
                username=username,
                password_hash=password_hash,
                password_salt=salt,
                password_params=params,
                now=self._timestamp(),
            )
        else:
            self._repository.set_gateway(
                enabled=False,
                username=current.username,
                password_hash=current.password_hash,
                password_salt=current.password_salt,
                password_params=current.password_params,
                now=self._timestamp(),
            )
        return self._repository.gateway()

    def basic_authorized(self, header: str | None) -> bool:
        """Check an Authorization header against the enabled Basic gateway."""

        config = self._repository.gateway()
        if not config.enabled:
            return True
        if not header:
            return False
        scheme, _, credentials = header.partition(" ")
        if scheme.lower() != "basic" or not credentials:
            return False
        try:
            decoded = base64.b64decode(credentials.strip(), validate=True).decode("utf-8")
        except (ValueError, UnicodeDecodeError):
            return False
        username, sep, password = decoded.partition(":")
        if not sep:
            return False
        username_ok = hmac.compare_digest(username.encode("utf-8"), config.username.encode("utf-8"))
        password_ok = verify_password(
            password,
            password_hash=config.password_hash,
            salt_hex=config.password_salt,
            params_json=config.password_params,
        )
        return username_ok and password_ok
