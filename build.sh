#!/usr/bin/env bash
# 编译 Go 版屏幕共享服务（多端模式），产物: ./screen-share-server
set -e
cd "$(dirname "$0")"

GO="$(command -v go || true)"
if [ -z "$GO" ]; then
  for c in "$HOME/.local/go/bin/go" /usr/local/go/bin/go /usr/lib/go/bin/go; do
    if [ -x "$c" ]; then GO="$c"; break; fi
  done
fi
if [ -z "$GO" ]; then
  echo "未找到 Go 工具链（需要 Go 1.25+）。可安装到 ~/.local/go 后重试。" >&2
  exit 1
fi

CGO_ENABLED=1 "$GO" build -trimpath -ldflags "-s -w" -o screen-share-server .
echo "编译完成: $(pwd)/screen-share-server ($(du -h screen-share-server | cut -f1))"
