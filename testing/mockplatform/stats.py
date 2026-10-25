'''Thread-safe platform call and submission statistics.'''

from __future__ import annotations

import threading
from typing import Any

from testing.mockplatform.scheduler import SchedulerSnapshot


class Stats:
    def __init__(self) -> None:
        self.lock = threading.Lock()
        self.solved: dict[str, str] = {}
        self.submissions: list[dict[str, Any]] = []
        self._rounds: dict[str, dict[str, Any]] = {}

    @staticmethod
    def _empty_round(round_id: str) -> dict[str, Any]:
        return {
            'round_id': round_id,
            'login_calls': 0,
            'list_calls': 0,
            'query_calls': 0,
            'download_calls': 0,
            'submit_calls': 0,
            'submissions': [],
            'solved': {},
        }

    def _round(self, snapshot: SchedulerSnapshot) -> dict[str, Any]:
        round_id = str(snapshot.round_id or '__global__')
        if round_id not in self._rounds:
            self._rounds[round_id] = self._empty_round(round_id)
        return self._rounds[round_id]

    def record_call(self, name: str, snapshot: SchedulerSnapshot) -> None:
        with self.lock:
            round_ = self._round(snapshot)
            if name in round_:
                round_[name] += 1

    def record_submission(
        self,
        pid: str,
        flag: str,
        outcome: str,
        snapshot: SchedulerSnapshot,
    ) -> None:
        entry = {
            'pid': pid,
            'flag': flag,
            'outcome': outcome,
            'round_id': snapshot.round_id,
            'phase': snapshot.phase,
        }
        with self.lock:
            self.submissions.append(entry)
            round_ = self._round(snapshot)
            round_['submissions'].append(entry)
            round_['submit_calls'] += 1
            if outcome == 'accepted':
                self.solved[pid] = flag
                round_['solved'][pid] = flag

    def is_solved(self, pid: str) -> bool:
        with self.lock:
            return pid in self.solved

    def as_dict(self) -> dict[str, Any]:
        with self.lock:
            rounds = {
                round_id: {
                    **dict(round_),
                    'submissions': list(round_['submissions']),
                    'solved': dict(round_['solved']),
                }
                for round_id, round_ in self._rounds.items()
            }
            totals = {
                name: sum(round_[name] for round_ in rounds.values())
                for name in ('login_calls', 'list_calls', 'query_calls', 'download_calls', 'submit_calls')
            }
            return {
                'rounds': rounds,
                'totals': totals,
                'submitted_flags': [item['flag'] for item in self.submissions],
                'submissions': list(self.submissions),
                'solved': dict(self.solved),
            }
