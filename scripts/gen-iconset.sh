#!/usr/bin/env bash
# 从 build/appicon.png 生成 macOS 的 icons.icns。
#
# wails3 的 update build-assets 不会从 PNG 重建 icns，图标改了必须显式跑一次：
#
#   ./scripts/gen-iconset.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC="${1:-$ROOT/build/appicon.png}"
OUT="${2:-$ROOT/build/darwin/icons.icns}"

if [ ! -f "$SRC" ]; then
  echo "找不到图标源文件：$SRC" >&2
  exit 1
fi

TMP="$(mktemp -d)/Nereus.iconset"
mkdir -p "$TMP"

for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "$SRC" --out "$TMP/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size * 2))" "$((size * 2))" "$SRC" --out "$TMP/icon_${size}x${size}@2x.png" >/dev/null
done

iconutil -c icns "$TMP" -o "$OUT"
echo "已生成 $OUT"
