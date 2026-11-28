#!/usr/bin/env bash
set -euo pipefail

# Build-time only. Requires network access to the configured PyPI mirrors.
# Portable self-location: works under bash and zsh, executed or sourced.
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT="${COBBLE_ROOT:-$(cd "$(dirname "$_cobble_self")/.." && pwd)}"
unset _cobble_self
PY="$ROOT/tools/bin/python"
REQ="$ROOT/tools/python-requirements.txt"
ZBAR_DIR="$ROOT/tools/rootfs/usr/lib/x86_64-linux-gnu"

if [ ! -x "$PY" ]; then
    echo "missing portable Python: $PY" >&2
    exit 1
fi

"$PY" -m pip install --upgrade --prefer-binary \
    -i https://pypi.tuna.tsinghua.edu.cn/simple \
    --extra-index-url https://pypi.org/simple \
    -r "$REQ"

# Qiling's declared python-fx dependency pins Pillow<11. The core emulator works
# without it, so keep the latest Pillow/image stack and skip that UI dependency.
"$PY" -m pip install --no-deps \
    -i https://pypi.tuna.tsinghua.edu.cn/simple \
    --extra-index-url https://pypi.org/simple \
    qiling==1.4.6

# pyzbar calls ctypes.util.find_library("zbar"), which needs the unversioned
# linker name even though the portable rootfs ships libzbar.so.0.
if [ -f "$ZBAR_DIR/libzbar.so.0.3.0" ]; then
    ln -sfn libzbar.so.0.3.0 "$ZBAR_DIR/libzbar.so"
fi

"$PY" -m pip freeze > "$ROOT/tools/python-freeze.txt"
echo "Python offline pack installed: $(wc -l < "$ROOT/tools/python-freeze.txt") distributions"
