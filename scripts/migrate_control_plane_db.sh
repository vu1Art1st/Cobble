#!/usr/bin/env bash
# ADR-0032: copy the Cairn-era control-plane SQLite database to the Cobble name.
# The old file is never deleted or renamed, and the copy is backed up first.
set -eu

if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT=$(cd "$(dirname "$_cobble_self")/.." && pwd)

SOURCE="${1:-$ROOT/control-plane/data/cairnre.sqlite3}"
DESTINATION="${2:-$ROOT/control-plane/data/cobble.sqlite3}"
BACKUP_DIR="$ROOT/var/backup"

if [ ! -f "$SOURCE" ]; then
  echo "源数据库不存在: $SOURCE" >&2
  exit 1
fi
if [ -f "$DESTINATION" ]; then
  echo "目标数据库已存在，拒绝覆盖: $DESTINATION" >&2
  exit 1
fi
mkdir -p "$(dirname "$DESTINATION")" "$BACKUP_DIR"
stamp=$(date +%Y%m%d-%H%M%S)
backup="$BACKUP_DIR/control-plane-db-$stamp.sqlite3"
cp -- "$SOURCE" "$backup"
cp -- "$SOURCE" "$DESTINATION"
if command -v sha256sum >/dev/null 2>&1; then
  src_hash=$(sha256sum "$SOURCE" | awk '{print $1}')
  dst_hash=$(sha256sum "$DESTINATION" | awk '{print $1}')
  if [ "$src_hash" != "$dst_hash" ]; then
    echo "复制校验失败；请检查 $DESTINATION" >&2
    exit 1
  fi
fi
echo "已备份到: $backup"
echo "已复制到: $DESTINATION"
echo "旧库保留: $SOURCE（确认无误后可自行归档，Cobble 不会删除它）"
