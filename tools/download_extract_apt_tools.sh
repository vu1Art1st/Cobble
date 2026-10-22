#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"; D="$ROOT/tools/debs"; R="$ROOT/tools/rootfs"
packages="file binutils xxd unzip openssl binwalk tshark libimage-exiftool-perl zbar-tools python3-pycryptodome python3-gmpy2 python3-scapy python3-bs4"
apt-cache depends --recurse --no-recommends --no-suggests --no-conflicts --no-breaks --no-replaces --no-enhances $packages 2>/dev/null \
  | awk '/^[[:alnum:]][[:alnum:]+.-]*(:[a-z0-9]+)?$/ {print}' \
  | grep -v ':i386$' \
  | sort -u > "$ROOT/tools/apt-packages.txt"
cd "$D"
while read -r pkg; do
  [ -z "$pkg" ] && continue
  if ls "${pkg}_"*.deb >/dev/null 2>&1; then continue; fi
  echo "[$(date -Is)] download $pkg"
  apt-get download "$pkg" >>"$ROOT/tools/logs/apt-download.log" 2>&1 || echo "WARN failed $pkg" >>"$ROOT/tools/logs/apt-download.log"
done < "$ROOT/tools/apt-packages.txt"
mkdir -p "$R"
for deb in "$D"/*.deb; do
  [ -e "$deb" ] || continue
  dpkg-deb -x "$deb" "$R"
done
echo "[$(date -Is)] apt extraction complete"
