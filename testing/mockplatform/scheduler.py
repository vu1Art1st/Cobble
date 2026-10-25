'''Time-based round scheduler for the mock contest platform.'''

from __future__ import annotations

import threading
import time
from dataclasses import dataclass
from typing import Callable

from testing.mockplatform.scenario import Scenario


class Phase:
    DEBUG = 'debug'
    RUNNING = 'running'
    ENDED = 'ended'


@dataclass(frozen=True)
class SchedulerSnapshot:
    round_index: int
    round_id: str | None
    phase: str
    remaining_s: float | None
    pids: tuple[str, ...]

    def as_dict(self) -> dict[str, object]:
        return {
            'round_index': self.round_index,
            'round_id': self.round_id,
            'phase': self.phase,
            'remaining_s': self.remaining_s,
            'pids': list(self.pids),
        }


class Scheduler:
    '''Compute the active round from elapsed scenario time.

    Automatic mode follows the wall clock. Manual mode advances only through
    the advance method, which keeps tests deterministic.
    '''

    def __init__(
        self,
        scenario: Scenario,
        *,
        auto: bool = True,
        clock: Callable[[], float] | None = None,
    ) -> None:
        self.scenario = scenario
        self.auto = auto
        self._clock = clock or time.monotonic
        self._start = self._clock()
        self._offset = 0.0
        self.lock = threading.Lock()

    def elapsed(self) -> float:
        with self.lock:
            if self.auto:
                return self._clock() - self._start + self._offset
            return self._offset

    def advance(self, seconds: float) -> SchedulerSnapshot:
        if seconds < 0:
            raise ValueError('seconds must be >= 0')
        with self.lock:
            self._offset += seconds
        return self.snapshot()

    def snapshot(self) -> SchedulerSnapshot:
        elapsed = self.elapsed()
        start = 0.0
        for index, round_ in enumerate(self.scenario.rounds):
            debug_end = start + round_.debug_seconds
            if elapsed < debug_end:
                return SchedulerSnapshot(
                    index, round_.round_id, Phase.DEBUG,
                    max(0.0, debug_end - elapsed), (),
                )
            if round_.running_seconds is None:
                return SchedulerSnapshot(index, round_.round_id, Phase.RUNNING, None, round_.pids)
            running_end = debug_end + round_.running_seconds
            if elapsed < running_end:
                return SchedulerSnapshot(
                    index, round_.round_id, Phase.RUNNING,
                    max(0.0, running_end - elapsed), round_.pids,
                )
            start = running_end
        return SchedulerSnapshot(len(self.scenario.rounds), None, Phase.ENDED, 0.0, ())

    def active_round(self):
        snapshot = self.snapshot()
        if snapshot.phase != Phase.RUNNING:
            return None
        return self.scenario.rounds[snapshot.round_index]
