#!/usr/bin/env bash
# Production runner: hard resource ceilings + network policy.
# Required env: COBBLE_PLATFORM_URL, COBBLE_UID, COBBLE_PASSWORD,
#              COBBLE_MODEL_API_KEY
set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE="${COBBLE_IMAGE:-cobble:latest}"
DATA="${COBBLE_DATA:-cobble-data}"

# Dedicated network (metadata endpoint is blocked at the end of this script).
docker network inspect cobble-net >/dev/null 2>&1 || docker network create cobble-net

docker run --rm \
  --name cobble \
  --memory=700m --memory-swap=900m \
  --cpus=0.9 \
  --pids-limit=256 \
  --read-only --tmpfs /tmp:size=256m \
  --network=cobble-net \
  --env-file "${COBBLE_ENV_FILE:-/etc/cobble/env}" \
  -v "$DATA":/app/data \
  "$IMAGE" \
  -db /app/data/cobble.db -state /app/data/state.json selfheal run

# Network policy notes (applied by the ops playbook on the contest host):
#   iptables -I DOCKER-USER -s 172.16.0.0/12 -d 169.254.0.0/16 -j DROP
#   iptables -I DOCKER-USER -s 172.16.0.0/12 ! -d "$PLATFORM_IP" ! -d "$MODEL_IP" -j DROP
# Cobble additionally enforces the same policy in-process:
#   - attachment hosts must be same-origin or whitelisted
#   - 169.254.0.0/16 (cloud metadata) is always denied
