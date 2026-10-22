#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"; T="$ROOT/tools"; D="$T/downloads"
rm -rf "$T/python" "$T/go"
mkdir -p "$T/python" "$T/go"
tar -xzf "$D/cpython-3.12.15+20261021-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz" -C "$T/python" --strip-components=1
tar -xzf "$D/go1.26.10.linux-amd64.tar.gz" -C "$T/go" --strip-components=1
test -x "$T/python/bin/python3"
test -x "$T/go/bin/go"
