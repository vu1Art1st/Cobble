#!/usr/bin/env bash
# Build and verify a self-contained Cobble release archive.
set -euo pipefail

# Portable self-location: works under bash and zsh, executed or sourced.
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT_DIR="$(cd "$(dirname "$_cobble_self")/.." && pwd)"
unset _cobble_self
cd "$ROOT_DIR"

die() {
  echo "package error: $*" >&2
  exit 1
}

cleanup() {
  if [[ -n "${WORKBENCH_RELEASE_DIR:-}" ]]; then
    (cd "$WORKBENCH_RELEASE_DIR" && ./start.sh stop >/dev/null 2>&1 || true)
  fi
  if [[ -n "${MOCK_PID:-}" ]]; then
    kill -TERM "$MOCK_PID" 2>/dev/null || true
    wait "$MOCK_PID" 2>/dev/null || true
  fi
  if [[ -n "${VERIFY_DIR:-}" ]]; then
    rm -rf "$VERIFY_DIR"
  fi
}
trap cleanup EXIT

REV="$(git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
esac

OUT_DIR="${COBBLE_DIST_DIR:-$ROOT_DIR/dist}"
ARCHIVE_NAME="${COBBLE_ARCHIVE_NAME:-Cobble-${REV}-linux-${ARCH}.tar.gz}"
ARCHIVE="$OUT_DIR/$ARCHIVE_NAME"
SHA_FILE="$ARCHIVE.sha256"
CHECK_PORT="${COBBLE_RELEASE_CHECK_PORT:-18082}"
WORKBENCH_PORT="${COBBLE_RELEASE_WORKBENCH_PORT:-18086}"
AGENT_PORT="${COBBLE_RELEASE_AGENT_PORT:-18087}"
WORKBENCH_RELEASE_DIR=""

[[ -x tools/bin/go ]] || die "missing tools/bin/go"
[[ -x tools/bin/python ]] || die "missing tools/bin/python"
[[ -d tools/opt/static-cli ]] || die "missing tools/opt/static-cli"

echo "[1/6] building Cobble"
./start.sh build
if [ -d frontend/node_modules ]; then
  echo "building frontend for the full workbench package"
  ( cd frontend && node node_modules/vite/bin/vite.js build ) || die "frontend build failed"
elif [ ! -f frontend/dist/index.html ]; then
  die "missing frontend/dist and frontend/node_modules; build the frontend before packaging the full workbench"
fi

echo "[2/6] creating $ARCHIVE"
mkdir -p "$OUT_DIR" dist
rm -f "$ARCHIVE" "$SHA_FILE"

package_paths=(
  AGENTS.md
  README.md
  go.mod
  go.sum
  pyproject.toml
  start.sh
  .gitignore
  benchmarks
  bin
  cmd
  control-plane
  deploy
  docs
  frontend
  internal
  profiles
  scripts
  skills
  testing
  tools
  vendor
  worker
)

# NOTE: loop variable must not be "path" (zsh binds it to PATH).
for _p in "${package_paths[@]}"; do
  [[ -e "$_p" ]] || die "missing package path: $_p"
done

tar \
  --sort=name \
  --owner=0 \
  --group=0 \
  --numeric-owner \
  --transform='flags=rh;s,^,Cobble/,' \
  --exclude='tools/logs' \
  --exclude='tools/run/*.pid' \
  --exclude='tools/run/*.log' \
  --exclude='tools/run/*.lock' \
  --exclude='control-plane/.venv' \
  --exclude='control-plane/data' \
  --exclude='control-plane/var' \
  --exclude='control-plane/.mypy_cache' \
  --exclude='control-plane/.ruff_cache' \
  --exclude='control-plane/.pytest_cache' \
  --exclude='frontend/node_modules' \
  --exclude='frontend/.vite' \
  --exclude='frontend/playwright-report' \
  --exclude='frontend/test-results' \
  --exclude='docs/prtseek-replication/prompts/phase-3.md' \
  --exclude='docs/prtseek-replication/prompts/phase-4.md' \
  --exclude='docs/prtseek-replication/prompts/phase-5.md' \
  --exclude='__pycache__' \
  --exclude='*.pyc' \
  -C "$ROOT_DIR" \
  -cf - "${package_paths[@]}" | gzip -1 -c > "$ARCHIVE"

gzip -t "$ARCHIVE"
sha256sum "$ARCHIVE" > "$SHA_FILE"

echo "[3/6] verifying archive manifest"
manifest="$(mktemp)"
tar -tzf "$ARCHIVE" > "$manifest"
for required in \
  Cobble/AGENTS.md \
  Cobble/bin/cobble \
  Cobble/profiles/contest.yaml \
  Cobble/start.sh \
  Cobble/worker/main.py \
  Cobble/tools/bin/python \
  Cobble/tools/bin/go \
  Cobble/tools/bin/cobble-toolcheck \
  Cobble/tools/manifest.json \
  Cobble/skills/manifest.json \
  Cobble/testing/mockplatform/cli.py \
  Cobble/tools/opt/static-cli \
  Cobble/deploy/cobble.env.example; do
  grep -Fxq "$required" "$manifest" || grep -Fxq "$required/" "$manifest" || {
    rm -f "$manifest"
    die "archive missing $required"
  }
done
for required in \
  Cobble/control-plane/pyproject.toml \
  Cobble/control-plane/uv.lock \
  Cobble/control-plane/src/cobble/main.py \
  Cobble/frontend/package.json \
  Cobble/frontend/src/main.tsx \
  Cobble/frontend/dist/index.html; do
  grep -Fxq "$required" "$manifest" || {
    rm -f "$manifest"
    die "full workbench archive missing $required"
  }
done
if grep -Eq '^Cobble/(cobble\.env|cookies\.json|var/|task/|dist/|\.git/)|^Cobble/(control-plane/(\.venv|data|var)/|frontend/node_modules/)' "$manifest"; then
  rm -f "$manifest"
  die "archive contains runtime, dependency or secret state"
fi
rm -f "$manifest"

echo "[4/6] extracting and running bundled toolcheck"
VERIFY_DIR="$(mktemp -d /tmp/cobble-release-verify.XXXXXX)"
tar -xzf "$ARCHIVE" -C "$VERIFY_DIR"
release_dir="$VERIFY_DIR/Cobble"
(cd "$release_dir" && ./start.sh build)
(cd "$release_dir" && source tools/env.sh && tools/bin/cobble-toolcheck)

echo "[5/6] checking extracted platform connectivity against bundled mock"
(
  cd "$release_dir"
  exec ./tools/bin/python scripts/mock_contest_platform.py \
    --host 127.0.0.1 \
    --port "$CHECK_PORT" \
    --base-url "http://127.0.0.1:$CHECK_PORT" \
    --uid cobble \
    --password pw \
    --fixture scripts/fixtures/contest/challenges.json \
    --downloads scripts/fixtures/contest/downloads \
    >mock-release-check.log 2>&1
) &
MOCK_PID=$!
for _ in $(seq 1 50); do
  grep -q 'MOCK_PLATFORM_READY' "$release_dir/mock-release-check.log" && break
  kill -0 "$MOCK_PID" 2>/dev/null || die "bundled mock failed to start"
  sleep 0.2
done
grep -q 'MOCK_PLATFORM_READY' "$release_dir/mock-release-check.log" || die "bundled mock did not become ready"

cat > "$release_dir/cobble.env" <<EOF
COBBLE_PLATFORM_URL=http://127.0.0.1:$CHECK_PORT
COBBLE_UID=cobble
COBBLE_PASSWORD=pw
COBBLE_MODEL_BASE_URL=http://127.0.0.1:9
COBBLE_MODEL_API_KEY=release-check
COBBLE_MODEL=release-check
COBBLE_MODEL_STREAM=false
COBBLE_COOKIE_PATH=var/data/cookies.json
COBBLE_DB=var/data/cobble.db
COBBLE_STATE=var/data/state.json
COBBLE_PID_FILE=var/data/cobble-supervisor.pid
COBBLE_LOG_FILE=var/data/logs/cobble.log
COBBLE_MODEL_AUDIT_PATH=var/data/model-calls/model-calls.jsonl
COBBLE_SELFHEAL_LOG_DIR=var/data/selfheal
COBBLE_AGENT_HOST=127.0.0.1
COBBLE_AGENT_PORT=$AGENT_PORT
COBBLE_WORKBENCH_READY_TIMEOUT=120
EOF
(cd "$release_dir" && ./start.sh check)
(cd "$release_dir/var" && env COBBLE_ROOT="$release_dir" COBBLE_WORKDIR=var COBBLE_TOOLS_MANIFEST=tools/manifest.json PYTHONDONTWRITEBYTECODE=1 "$release_dir/tools/bin/python" "$release_dir/worker/tests/test_run_tool.py" -v)

echo "[6/6] verifying extracted full workbench (control-plane + frontend)"
if [[ "$WORKBENCH_PORT" = "$CHECK_PORT" || "$AGENT_PORT" = "$CHECK_PORT" || "$WORKBENCH_PORT" = "$AGENT_PORT" ]]; then
  die "release check ports must be distinct (mock=$CHECK_PORT, workbench=$WORKBENCH_PORT, agent=$AGENT_PORT)"
fi
export UV_CACHE_DIR="${UV_CACHE_DIR:-$ROOT_DIR/var/cache/uv}"
WORKBENCH_RELEASE_DIR="$release_dir"
WORKBENCH_URL="http://127.0.0.1:$WORKBENCH_PORT"
(cd "$release_dir" && ./start.sh workbench --no-build --port "$WORKBENCH_PORT") || die "full workbench failed to start from the release package"
wb_ok=1
wb_health="$(curl -fsS -m 10 "$WORKBENCH_URL/api/v1/health" 2>/dev/null || true)"
echo "$wb_health" | grep -q '"status":"ok"' || { echo "workbench health unexpected: $wb_health" >&2; wb_ok=0; }
wb_page_file="$(mktemp)"
wb_page="$(curl -sS -o "$wb_page_file" -w '%{http_code}' -m 10 "$WORKBENCH_URL/" 2>/dev/null || true)"
[ "$wb_page" = "200" ] || { echo "workbench page HTTP=$wb_page" >&2; wb_ok=0; }
grep -qi 'Cobble' "$wb_page_file" 2>/dev/null || { echo "workbench page does not look like the Cobble shell" >&2; wb_ok=0; }
rm -f "$wb_page_file"
wb_api="$(curl -sS -o /dev/null -w '%{http_code}' -m 10 "$WORKBENCH_URL/api/v1/agent/sessions" 2>/dev/null || true)"
[ "$wb_api" = "401" ] || { echo "expected unauthenticated agent API 401, got $wb_api" >&2; wb_ok=0; }
wb_auth="$(curl -fsS -m 10 "$WORKBENCH_URL/api/v1/auth/status" 2>/dev/null || true)"
echo "$wb_auth" | grep -q '"initialized"' || { echo "auth status unexpected: $wb_auth" >&2; wb_ok=0; }
(cd "$release_dir" && ./start.sh stop) || true
WORKBENCH_RELEASE_DIR=""
[ "$wb_ok" -eq 1 ] || die "full workbench verification failed"

rm -f "$release_dir/cobble.env" "$release_dir/mock-release-check.log"

kill -TERM "$MOCK_PID" 2>/dev/null || true
wait "$MOCK_PID" 2>/dev/null || true
MOCK_PID=""

echo "release archive: $ARCHIVE"
echo "sha256: $(cut -d' ' -f1 "$SHA_FILE")"
