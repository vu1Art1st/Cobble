#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"
D="$ROOT/tools/downloads"
IP="5.135.5.132"
GHIDRA_URL="https://ghproxy.net/https://github.com/NationalSecurityAgency/ghidra/releases/download/Ghidra_12.2_build/ghidra_12.2_PUBLIC_20261016.zip"
JDK_URL="https://ghproxy.net/https://github.com/adoptium/temurin25-binaries/releases/download/jdk-25.0.5%2B8/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz"
echo "[$(date -Is)] downloading Ghidra 12.2"
curl -fL --retry 5 --retry-delay 3 --connect-timeout 20 --resolve ghproxy.net:443:$IP "$GHIDRA_URL" -o "$D/ghidra_12.2_PUBLIC_20261016.zip.part"
mv "$D/ghidra_12.2_PUBLIC_20261016.zip.part" "$D/ghidra_12.2_PUBLIC_20261016.zip"
echo "2c2cd776db3c1f6a097ba418922378ac3649cadd5e844a6f5f088ae628a7be67  $D/ghidra_12.2_PUBLIC_20261016.zip" | sha256sum -c -
echo "[$(date -Is)] downloading Temurin JDK 25.0.5+8"
curl -fL --retry 5 --retry-delay 3 --connect-timeout 20 --resolve ghproxy.net:443:$IP "$JDK_URL" -o "$D/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz.part"
mv "$D/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz.part" "$D/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz"
echo "68982529869257d0ee6b824ec5aa270ff8b118bb438670da0b97ebdab178d7fb  $D/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz" | sha256sum -c -
echo "[$(date -Is)] downloads complete"
