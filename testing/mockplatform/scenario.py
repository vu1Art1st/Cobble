'''Scenario loading and validation for the mock contest platform.'''

from __future__ import annotations

import json
from dataclasses import dataclass
from pathlib import Path
from typing import Any


@dataclass(frozen=True)
class RoundScenario:
    round_id: str
    challenges: tuple[dict[str, Any], ...]
    debug_seconds: float
    running_seconds: float | None

    @property
    def pids(self) -> tuple[str, ...]:
        return tuple(str(item['pid']) for item in self.challenges)

    def challenge_by_pid(self, pid: str) -> dict[str, Any] | None:
        return next((item for item in self.challenges if str(item['pid']) == pid), None)


@dataclass(frozen=True)
class Scenario:
    rounds: tuple[RoundScenario, ...]
    downloads: Path
    source: Path

    @property
    def challenges_by_pid(self) -> dict[str, dict[str, Any]]:
        return {
            str(challenge['pid']): challenge
            for round_ in self.rounds
            for challenge in round_.challenges
        }

    @property
    def mock_flags(self) -> dict[str, str]:
        return {
            pid: str(challenge['mock_flag'])
            for pid, challenge in self.challenges_by_pid.items()
            if challenge.get('mock_flag')
        }

    def challenge(self, pid: str) -> dict[str, Any] | None:
        return self.challenges_by_pid.get(pid)


def _read_json(path: Path) -> dict[str, Any]:
    try:
        value = json.loads(path.read_text(encoding='utf-8'))
    except json.JSONDecodeError as exc:
        raise SystemExit(f'invalid JSON in {path}: {exc}') from exc
    if not isinstance(value, dict):
        raise SystemExit(f'scenario root must be an object: {path}')
    return value


def _number(value: Any, field: str, *, minimum: float = 0.0) -> float:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        raise SystemExit(f'{field} must be a number')
    result = float(value)
    if result < minimum:
        raise SystemExit(f'{field} must be >= {minimum}')
    return result


def _round_id(value: Any, index: int) -> str:
    if value is None or str(value).strip() == '':
        return f'round-{index + 1:02d}'
    return str(value)


def _challenges(value: Any, source: Path) -> list[dict[str, Any]]:
    if not isinstance(value, list):
        raise SystemExit(f'challenges must be an array in {source}')
    result: list[dict[str, Any]] = []
    for index, item in enumerate(value):
        if not isinstance(item, dict):
            raise SystemExit(f'challenge #{index} in {source} must be an object')
        pid = item.get('pid')
        if not isinstance(pid, str) or not pid.strip():
            raise SystemExit(f'challenge #{index} in {source} is missing a non-empty pid')
        if not item.get('mock_flag') and not item.get('expected_flags'):
            raise SystemExit(f'challenge {pid} has neither mock_flag nor expected_flags')
        result.append(dict(item))
    return result


def _validate_attachments(scenario: Scenario) -> None:
    root = scenario.downloads.resolve()
    for round_ in scenario.rounds:
        for challenge in round_.challenges:
            attachment = challenge.get('attachment')
            if not attachment:
                continue
            if '/' in attachment or attachment in {'.', '..'}:
                raise SystemExit(f"invalid attachment name for {challenge['pid']}: {attachment}")
            target = (root / attachment).resolve()
            if target.parent != root or not target.is_file():
                raise SystemExit(f"attachment for {challenge['pid']} not found: {target}")


def _scenario_rounds(data: dict[str, Any], source: Path) -> list[RoundScenario]:
    default_debug = _number(data.get('debug_seconds', 0), 'debug_seconds')
    running_value = data.get('running_seconds')
    default_running = None if running_value is None else _number(running_value, 'running_seconds')

    if isinstance(data.get('rounds'), list):
        rounds: list[RoundScenario] = []
        for index, raw in enumerate(data['rounds']):
            if not isinstance(raw, dict):
                raise SystemExit(f'round #{index} in {source} must be an object')
            challenges = _challenges(raw.get('challenges', []), source)
            if not challenges:
                raise SystemExit(f'round #{index} in {source} has no challenges')
            debug = _number(raw.get('debug_seconds', default_debug), f'round #{index} debug_seconds')
            running_raw = raw.get('running_seconds', default_running)
            running = None if running_raw is None else _number(running_raw, f'round #{index} running_seconds')
            if running is not None and running <= 0:
                raise SystemExit(f'round #{index} running_seconds must be > 0')
            rounds.append(RoundScenario(
                round_id=_round_id(raw.get('round_id'), index),
                challenges=tuple(challenges),
                debug_seconds=debug,
                running_seconds=running,
            ))
        if not rounds:
            raise SystemExit(f'scenario has no rounds: {source}')
        return rounds

    challenges = _challenges(data.get('challenges', []), source)
    if not challenges:
        raise SystemExit(f'no challenges in {source}')
    round_size = int(data.get('round_size', len(challenges)))
    if round_size <= 0:
        raise SystemExit('round_size must be > 0')
    groups = [challenges[i:i + round_size] for i in range(0, len(challenges), round_size)]
    return [
        RoundScenario(
            round_id=_round_id(data.get('round_id'), index),
            challenges=tuple(group),
            debug_seconds=default_debug,
            running_seconds=default_running,
        )
        for index, group in enumerate(groups)
    ]


def load_scenario(
    path: Path,
    downloads: Path,
    *,
    legacy_debug_seconds: float = 0.0,
    legacy_running_seconds: float | None = None,
) -> Scenario:
    '''Load a scenario without any dependency on Cobble runtime code.'''
    source = path.resolve()
    data = _read_json(source)
    rounds = _scenario_rounds(data, source)
    if legacy_debug_seconds > 0:
        rounds = tuple(RoundScenario(item.round_id, item.challenges, float(legacy_debug_seconds), item.running_seconds) for item in rounds)
    if legacy_running_seconds is not None:
        if legacy_running_seconds <= 0:
            raise SystemExit('--round-seconds must be > 0')
        rounds = tuple(RoundScenario(item.round_id, item.challenges, item.debug_seconds, float(legacy_running_seconds)) for item in rounds)
    scenario = Scenario(rounds=tuple(rounds), downloads=downloads.resolve(), source=source)
    seen: set[str] = set()
    for round_ in scenario.rounds:
        for pid in round_.pids:
            if pid in seen:
                raise SystemExit(f'duplicate pid across rounds: {pid}')
            seen.add(pid)
    _validate_attachments(scenario)
    return scenario
