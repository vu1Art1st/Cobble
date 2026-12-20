"""SQLite storage for the BFF security domain (users, sessions, gateway config).

These tables belong to the control-plane BFF only; they are never Agent facts.
"""

from __future__ import annotations

import sqlite3
from dataclasses import dataclass

from cobble.errors import StorageError
from cobble.storage.database import SqliteDatabase


@dataclass(frozen=True, slots=True)
class AuthUser:
    id: str
    username: str
    password_hash: str
    password_salt: str
    password_params: str
    created_at: int
    updated_at: int
    password_changed_at: int
    terms_accepted_at: int = 0


@dataclass(frozen=True, slots=True)
class AuthSession:
    id: str
    user_id: str
    token_hash: str
    csrf_token: str
    created_at: int
    last_seen_at: int
    idle_expires_at: int
    absolute_expires_at: int
    revoked_at: int
    ip: str
    user_agent: str


@dataclass(frozen=True, slots=True)
class BasicGatewayConfig:
    enabled: bool
    username: str
    password_hash: str
    password_salt: str
    password_params: str
    updated_at: int


def _user(row: sqlite3.Row) -> AuthUser:
    return AuthUser(
        id=str(row[0]),
        username=str(row[1]),
        password_hash=str(row[2]),
        password_salt=str(row[3]),
        password_params=str(row[4]),
        created_at=int(row[5]),
        updated_at=int(row[6]),
        password_changed_at=int(row[7]),
        terms_accepted_at=int(row[8]) if len(row) > 8 else 0,
    )


def _session(row: sqlite3.Row) -> AuthSession:
    return AuthSession(
        id=str(row[0]),
        user_id=str(row[1]),
        token_hash=str(row[2]),
        csrf_token=str(row[3]),
        created_at=int(row[4]),
        last_seen_at=int(row[5]),
        idle_expires_at=int(row[6]),
        absolute_expires_at=int(row[7]),
        revoked_at=int(row[8]),
        ip=str(row[9]),
        user_agent=str(row[10]),
    )


class AuthRepository:
    """Short-lived connections to the auth tables."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    # ---- users ----

    def user_count(self) -> int:
        with self._database.connect() as connection:
            row = connection.execute("SELECT COUNT(*) FROM auth_users").fetchone()
        return int(row[0]) if row is not None else 0

    def get_user_by_username(self, username: str) -> AuthUser | None:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT id, username, password_hash, password_salt, password_params, "
                "created_at, updated_at, password_changed_at, terms_accepted_at "
                "FROM auth_users WHERE username = ?",
                (username,),
            ).fetchone()
        return _user(row) if row is not None else None

    def get_user(self, user_id: str) -> AuthUser | None:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT id, username, password_hash, password_salt, password_params, "
                "created_at, updated_at, password_changed_at, terms_accepted_at "
                "FROM auth_users WHERE id = ?",
                (user_id,),
            ).fetchone()
        return _user(row) if row is not None else None

    def init_first_user(
        self,
        *,
        user_id: str,
        username: str,
        password_hash: str,
        password_salt: str,
        password_params: str,
        now: int,
        terms_accepted_at: int = 0,
    ) -> AuthUser:
        """Create the only user when none exists, inside one immediate transaction.

        Two concurrent setup requests race on the write lock; the loser sees the
        first user and returns None from the count check before inserting.
        """

        with self._database.transaction() as connection:
            row = connection.execute("SELECT COUNT(*) FROM auth_users").fetchone()
            if row is not None and int(row[0]) > 0:
                raise AlreadyInitializedError
            connection.execute(
                "INSERT INTO auth_users (id, username, password_hash, password_salt, "
                "password_params, created_at, updated_at, password_changed_at, terms_accepted_at) "
                "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
                (
                    user_id,
                    username,
                    password_hash,
                    password_salt,
                    password_params,
                    now,
                    now,
                    now,
                    terms_accepted_at,
                ),
            )
        created = self.get_user_by_username(username)
        if created is None:
            raise StorageError("The initialized user could not be read back")
        return created

    def set_password(
        self,
        user_id: str,
        *,
        password_hash: str,
        password_salt: str,
        password_params: str,
        now: int,
    ) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "UPDATE auth_users SET password_hash = ?, password_salt = ?, "
                "password_params = ?, updated_at = ?, password_changed_at = ? WHERE id = ?",
                (password_hash, password_salt, password_params, now, now, user_id),
            )

    # ---- sessions ----

    def create_session(
        self,
        *,
        session_id: str,
        user_id: str,
        token_hash: str,
        csrf_token: str,
        created_at: int,
        idle_expires_at: int,
        absolute_expires_at: int,
        ip: str,
        user_agent: str,
    ) -> AuthSession:
        with self._database.transaction() as connection:
            connection.execute(
                "INSERT INTO auth_sessions (id, user_id, token_hash, csrf_token, created_at, "
                "last_seen_at, idle_expires_at, absolute_expires_at, revoked_at, ip, user_agent) "
                "VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)",
                (
                    session_id,
                    user_id,
                    token_hash,
                    csrf_token,
                    created_at,
                    created_at,
                    idle_expires_at,
                    absolute_expires_at,
                    ip[:128],
                    user_agent[:512],
                ),
            )
        session = self.get_session_by_id(session_id)
        if session is None:
            raise StorageError("The session could not be read back")
        return session

    def get_session_by_id(self, session_id: str) -> AuthSession | None:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT id, user_id, token_hash, csrf_token, created_at, last_seen_at, "
                "idle_expires_at, absolute_expires_at, revoked_at, ip, user_agent "
                "FROM auth_sessions WHERE id = ?",
                (session_id,),
            ).fetchone()
        return _session(row) if row is not None else None

    def get_session_by_token_hash(self, token_hash: str) -> AuthSession | None:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT id, user_id, token_hash, csrf_token, created_at, last_seen_at, "
                "idle_expires_at, absolute_expires_at, revoked_at, ip, user_agent "
                "FROM auth_sessions WHERE token_hash = ?",
                (token_hash,),
            ).fetchone()
        return _session(row) if row is not None else None

    def touch_session(self, session_id: str, *, last_seen_at: int, idle_expires_at: int) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "UPDATE auth_sessions SET last_seen_at = ?, idle_expires_at = ? "
                "WHERE id = ? AND revoked_at = 0",
                (last_seen_at, idle_expires_at, session_id),
            )

    def revoke_session(self, session_id: str, *, now: int) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "UPDATE auth_sessions SET revoked_at = ? WHERE id = ? AND revoked_at = 0",
                (now, session_id),
            )

    def revoke_all_sessions(self, user_id: str, *, now: int) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "UPDATE auth_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at = 0",
                (now, user_id),
            )

    def revoke_other_sessions(self, user_id: str, keep_session_id: str, *, now: int) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "UPDATE auth_sessions SET revoked_at = ? "
                "WHERE user_id = ? AND id != ? AND revoked_at = 0",
                (now, user_id, keep_session_id),
            )

    def list_sessions(self, user_id: str) -> list[AuthSession]:
        with self._database.connect() as connection:
            rows = connection.execute(
                "SELECT id, user_id, token_hash, csrf_token, created_at, last_seen_at, "
                "idle_expires_at, absolute_expires_at, revoked_at, ip, user_agent "
                "FROM auth_sessions WHERE user_id = ? ORDER BY created_at DESC LIMIT 50",
                (user_id,),
            ).fetchall()
        return [_session(row) for row in rows]

    # ---- login attempts ----

    def record_login_attempt(self, *, username: str, ip: str, success: bool, now: int) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "INSERT INTO auth_login_attempts (username, ip, success, created_at) "
                "VALUES (?, ?, ?, ?)",
                (username[:128], ip[:128], 1 if success else 0, now),
            )
            # Keep only a recent window so the table cannot grow without bound.
            connection.execute(
                "DELETE FROM auth_login_attempts WHERE created_at < ?",
                (now - 86_400,),
            )

    def recent_failures(self, *, username: str, ip: str, since: int) -> tuple[int, int]:
        """Return (failures for this username+ip, failures for this ip)."""

        with self._database.connect() as connection:
            pair = connection.execute(
                "SELECT COUNT(*) FROM auth_login_attempts WHERE success = 0 AND username = ? "
                "AND ip = ? AND created_at >= ?",
                (username[:128], ip[:128], since),
            ).fetchone()
            total = connection.execute(
                "SELECT COUNT(*) FROM auth_login_attempts WHERE success = 0 AND ip = ? "
                "AND created_at >= ?",
                (ip[:128], since),
            ).fetchone()
        return (int(pair[0]) if pair is not None else 0, int(total[0]) if total is not None else 0)

    # ---- gateway config ----

    def gateway(self) -> BasicGatewayConfig:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT basic_enabled, basic_username, basic_password_hash, basic_password_salt, "
                "basic_password_params, updated_at FROM auth_gateway_config WHERE id = 1"
            ).fetchone()
        if row is None:
            return BasicGatewayConfig(False, "", "", "", "{}", 0)
        return BasicGatewayConfig(
            enabled=bool(row[0]),
            username=str(row[1]),
            password_hash=str(row[2]),
            password_salt=str(row[3]),
            password_params=str(row[4]),
            updated_at=int(row[5]),
        )

    def set_gateway(
        self,
        *,
        enabled: bool,
        username: str,
        password_hash: str,
        password_salt: str,
        password_params: str,
        now: int,
    ) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                "INSERT INTO auth_gateway_config (id, basic_enabled, basic_username, "
                "basic_password_hash, basic_password_salt, basic_password_params, updated_at) "
                "VALUES (1, ?, ?, ?, ?, ?, ?) "
                "ON CONFLICT(id) DO UPDATE SET basic_enabled = excluded.basic_enabled, "
                "basic_username = excluded.basic_username, "
                "basic_password_hash = excluded.basic_password_hash, "
                "basic_password_salt = excluded.basic_password_salt, "
                "basic_password_params = excluded.basic_password_params, "
                "updated_at = excluded.updated_at",
                (1 if enabled else 0, username, password_hash, password_salt, password_params, now),
            )


class AlreadyInitializedError(Exception):
    """Internal sentinel: the first user already exists."""
