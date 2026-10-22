#!/usr/bin/env bash
# Heartbeat watchdog: exits non-zero if state.json is stale, so systemd (or a
# cron wrapper) can restart the agent. Usage: healthcheck.sh <state.json> [max_age_s]
set -euo pipefail

STATE="${1:?usage: healthcheck.sh <state.json> [max_age_s]}"
MAX_AGE="${2:-90}"

if [ ! -f "$STATE" ]; then
  echo "state file missing: $STATE" >&2
  exit 1
fi

now="$(date +%s)"
mtime="$(stat -c %Y "$STATE")"
age=$((now - mtime))
if [ "$age" -gt "$MAX_AGE" ]; then
  echo "heartbeat stale: ${age}s > ${MAX_AGE}s" >&2
  exit 2
fi
echo "heartbeat ok: ${age}s"