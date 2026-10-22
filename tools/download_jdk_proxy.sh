#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"; D="$ROOT/tools/downloads"
export https_proxy='http://10.28.0.1:12306' http_proxy='http://10.28.0.1:12306'
url='https://github.com/adoptium/temurin25-binaries/releases/download/jdk-25.0.5%2B8/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz'
out="$D/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz"
echo "[$(date -Is)] resuming JDK via proxy"
curl -fL -C - --retry 5 --retry-delay 3 --connect-timeout 20 "$url" -o "$out"
echo "68982529869257d0ee6b824ec5aa270ff8b118bb438670da0b97ebdab178d7fb  $out" | sha256sum -c -
echo "[$(date -Is)] JDK complete"
