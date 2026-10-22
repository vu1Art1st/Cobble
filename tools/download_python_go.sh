#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"; D="$ROOT/tools/downloads"
export https_proxy='http://10.28.0.1:12306' http_proxy='http://10.28.0.1:12306'
PY_NAME='cpython-3.12.15+20261021-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz'
PY_URL='https://github.com/astral-sh/python-build-standalone/releases/download/20261021/cpython-3.12.15%2B20261021-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz'
PY_SHA='6d7521138fd33afddc1ccd08abb007d9a2829e38117c2576f9efdc0ec73ce772'
GO_NAME='go1.26.10.linux-amd64.tar.gz'
GO_URL='https://go.dev/dl/go1.26.10.linux-amd64.tar.gz'
GO_SHA='ccfe7ae822d2c2f41f4fe7c956199967a4dac22d0ee0d2b2bfdb440aab3b20c5'
curl -fL --retry 5 --retry-delay 3 --connect-timeout 20 "$PY_URL" -o "$D/$PY_NAME.part"
mv "$D/$PY_NAME.part" "$D/$PY_NAME"
echo "$PY_SHA  $D/$PY_NAME" | sha256sum -c -
curl -fL --retry 5 --retry-delay 3 --connect-timeout 20 "$GO_URL" -o "$D/$GO_NAME.part"
mv "$D/$GO_NAME.part" "$D/$GO_NAME"
echo "$GO_SHA  $D/$GO_NAME" | sha256sum -c -
