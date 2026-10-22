#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"
D="$ROOT/tools/downloads"; IP=5.135.5.132
dl(){ name="$1"; path="$2"; echo "[$(date -Is)] $name"; curl -fL --retry 5 --retry-delay 3 --connect-timeout 20 --resolve ghproxy.net:443:$IP "https://ghproxy.net/https://github.com/$path" -o "$D/$name.part"; mv "$D/$name.part" "$D/$name"; }
dl radare2_6.2.4_amd64.deb radareorg/radare2/releases/download/6.2.4/radare2_6.2.4_amd64.deb
dl radare2-checksums.txt radareorg/radare2/releases/download/6.2.4/checksums.txt
dl upx-5.2.1-amd64_linux.tar.xz upx/upx/releases/download/v5.2.1/upx-5.2.1-amd64_linux.tar.xz
dl 7z2605-linux-x64.tar.xz ip7z/7zip/releases/download/26.05/7z2605-linux-x64.tar.xz
sha256sum "$D/radare2_6.2.4_amd64.deb" "$D/upx-5.2.1-amd64_linux.tar.xz" "$D/7z2605-linux-x64.tar.xz" > "$D/release-binaries.sha256"
echo "[$(date -Is)] portable release binary downloads complete"
