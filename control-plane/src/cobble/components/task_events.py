"""Task event append, notification, and replay reads."""

import asyncio
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager

from cobble.storage.events import TaskEventRecord, TaskEventRepository
from cobble.storage.json_values import JsonObject


class TaskEventLog:
    """Append durable events and notify active SSE readers."""

    def __init__(self, events: TaskEventRepository) -> None:
        self._events = events
        self._waiters: dict[str, dict[int, tuple[asyncio.Event, asyncio.AbstractEventLoop]]] = {}

    def append(
        self,
        *,
        task_id: str,
        kind: str,
        actor: str,
        payload: JsonObject,
    ) -> TaskEventRecord:
        """Append an event, then wake local readers."""

        record = self._events.append(
            task_id=task_id,
            kind=kind,
            actor=actor,
            payload=payload,
        )
        self._publish(task_id)
        return record

    def list_after(
        self,
        *,
        task_id: str,
        after_seq: int,
        limit: int = 200,
    ) -> tuple[TaskEventRecord, ...]:
        """Read persisted events after a sequence number."""

        return self._events.list_after(task_id=task_id, after_seq=after_seq, limit=limit)

    def latest_seq(self, task_id: str) -> int:
        """Return the current task event sequence."""

        return self._events.latest_seq(task_id)

    @asynccontextmanager
    async def subscribe(self, task_id: str) -> AsyncIterator[asyncio.Event]:
        """Wait for a local notification after an event is persisted."""

        waiter = asyncio.Event()
        loop = asyncio.get_running_loop()
        task_waiters = self._waiters.setdefault(task_id, {})
        waiter_id = id(waiter)
        task_waiters[waiter_id] = (waiter, loop)
        try:
            yield waiter
        finally:
            task_waiters.pop(waiter_id, None)
            if not task_waiters:
                self._waiters.pop(task_id, None)

    def _publish(self, task_id: str) -> None:
        for waiter, loop in tuple(self._waiters.get(task_id, {}).values()):
            try:
                loop.call_soon_threadsafe(waiter.set)
            except RuntimeError:
                continue
