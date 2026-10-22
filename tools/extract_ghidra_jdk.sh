#!/usr/bin/env bash
set -euo pipefail
ROOT="${COBBLE_ROOT:-$HOME/Cobble}"; T="$ROOT/tools"; O="$T/opt"; D="$T/downloads"
rm -rf "$O/ghidra_12.2_PUBLIC" "$O/jdk-25.0.5+8"
mkdir -p "$O"
echo "[$(date -Is)] extracting Ghidra"
unzip -q "$D/ghidra_12.2_PUBLIC_20261016.zip" -d "$O"
echo "[$(date -Is)] extracting JDK"
tar -xf "$D/OpenJDK25U-jdk_x64_linux_hotspot_25.0.5_8.tar.gz" -C "$O"
test -x "$O/ghidra_12.2_PUBLIC/support/analyzeHeadless"
test -x "$O/jdk-25.0.5+8/bin/java"
echo "[$(date -Is)] extraction complete"
