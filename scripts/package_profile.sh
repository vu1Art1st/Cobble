#!/usr/bin/env bash
# Build a profile-scoped Cobble manifest or archive from one repository.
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

PROFILE="${1:-contest}"
MODE="${2:-archive}"
case "$PROFILE" in full|contest|mini) ;; *) echo "unsupported profile: $PROFILE" >&2; exit 2 ;; esac
case "$MODE" in archive|--manifest-only) ;; *) echo "unsupported mode: $MODE" >&2; exit 2 ;; esac

PROFILE_FILE="profiles/$PROFILE.yaml"
[[ -f "$PROFILE_FILE" ]] || { echo "missing $PROFILE_FILE" >&2; exit 1; }
[[ -x tools/bin/go ]] || { echo "missing tools/bin/go" >&2; exit 1; }

if [[ "$MODE" == "--manifest-only" ]]; then
  printf '%s
' "profiles/$PROFILE.yaml" bin/cobble worker/main.py tools/manifest.json tools/toolcheck.json \
    tools/env.sh tools/cobble-toolcheck tools/wrappers
  if [[ "$PROFILE" == "full" ]]; then
    printf '%s
' control-plane/src control-plane/config control-plane/migrations frontend/dist
  fi
  exit 0
fi

STAGE="$(mktemp -d /tmp/cobble-profile.XXXXXX)"
cleanup() { rm -rf -- "$STAGE"; }
trap cleanup EXIT

mkdir -p "$STAGE/Cobble/bin" "$STAGE/Cobble/profiles" "$STAGE/Cobble/worker" "$STAGE/Cobble/tools"
tools/bin/go build -trimpath -o "$STAGE/Cobble/bin/cobble" ./cmd/cobble
cp "$PROFILE_FILE" "$STAGE/Cobble/profiles/$PROFILE.yaml"
cp worker/main.py "$STAGE/Cobble/worker/main.py"
cp -a worker/handlers "$STAGE/Cobble/worker/handlers"
cp -a worker/runtime "$STAGE/Cobble/worker/runtime"
cp -a cmd internal go.mod go.sum vendor "$STAGE/Cobble/"
cp -a skills "$STAGE/Cobble/skills"
cp tools/manifest.json "$STAGE/Cobble/tools/manifest.json"
cp tools/toolcheck.json "$STAGE/Cobble/tools/toolcheck.json"
# tools/bin holds symlinks into tools/wrappers, and the wrappers source
# tools/env.sh; without these the staged profile ships dangling links.
cp tools/env.sh "$STAGE/Cobble/tools/env.sh"
cp tools/cobble-toolcheck "$STAGE/Cobble/tools/cobble-toolcheck"
cp -a tools/wrappers "$STAGE/Cobble/tools/wrappers"
cp -a tools/bin "$STAGE/Cobble/tools/bin"
cp -a tools/python "$STAGE/Cobble/tools/python"

if [[ "$PROFILE" == "full" ]]; then
  mkdir -p "$STAGE/Cobble/control-plane" "$STAGE/Cobble/frontend"
  cp -a control-plane/src control-plane/config control-plane/migrations control-plane/prompts \
    control-plane/pyproject.toml control-plane/uv.lock "$STAGE/Cobble/control-plane/"
  cp -a frontend/dist "$STAGE/Cobble/frontend/dist"
fi

mkdir -p dist
ARCHIVE="dist/Cobble-${PROFILE}-$(git rev-parse --short=12 HEAD)-linux-amd64.tar.gz"
tar -C "$STAGE" --sort=name --owner=0 --group=0 --numeric-owner -czf "$ARCHIVE" Cobble
sha256sum "$ARCHIVE" > "$ARCHIVE.sha256"
printf '%s\n' "$ARCHIVE"
