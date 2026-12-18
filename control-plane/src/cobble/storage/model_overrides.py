"""Storage for partial per-task and per-session model overrides."""

from __future__ import annotations

from dataclasses import dataclass

from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text

_SCOPE_TYPES = frozenset({"task", "session"})


@dataclass(frozen=True, slots=True)
class ModelOverrideRecord:
    """One layer's partial override document."""

    scope_type: str
    scope_id: str
    overrides: JsonObject
    created_at: str
    updated_at: str


class ModelOverrideRepository:
    """Persist one partial override document per task or session."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def get(self, scope_type: str, scope_id: str) -> ModelOverrideRecord | None:
        self._require_scope(scope_type)
        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT scope_type, scope_id, overrides_json, created_at, updated_at
                FROM model_scope_overrides
                WHERE scope_type = ? AND scope_id = ?
                """,
                (scope_type, scope_id),
            ).fetchone()
        if row is None:
            return None
        return ModelOverrideRecord(
            scope_type=str(row["scope_type"]),
            scope_id=str(row["scope_id"]),
            overrides=decode_json_object(str(row["overrides_json"])),
            created_at=str(row["created_at"]),
            updated_at=str(row["updated_at"]),
        )

    def upsert(
        self, scope_type: str, scope_id: str, overrides: JsonObject
    ) -> ModelOverrideRecord:
        self._require_scope(scope_type)
        encoded, _ = encode_json_object(overrides)
        now = utc_now_text()
        with self._database.transaction() as connection:
            connection.execute(
                """
                INSERT INTO model_scope_overrides
                    (scope_type, scope_id, overrides_json, created_at, updated_at)
                VALUES (?, ?, ?, ?, ?)
                ON CONFLICT(scope_type, scope_id) DO UPDATE SET
                    overrides_json = excluded.overrides_json,
                    updated_at = excluded.updated_at
                """,
                (scope_type, scope_id, encoded, now, now),
            )
        record = self.get(scope_type, scope_id)
        if record is None:
            raise AssertionError("model override row vanished after upsert")
        return record

    def delete(self, scope_type: str, scope_id: str) -> bool:
        self._require_scope(scope_type)
        with self._database.transaction() as connection:
            result = connection.execute(
                "DELETE FROM model_scope_overrides WHERE scope_type = ? AND scope_id = ?",
                (scope_type, scope_id),
            )
        return result.rowcount > 0

    @staticmethod
    def _require_scope(scope_type: str) -> None:
        if scope_type not in _SCOPE_TYPES:
            raise ValueError(f"unsupported model override scope {scope_type!r}")
