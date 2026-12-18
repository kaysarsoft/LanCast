#!/usr/bin/env bash
# 启动 Go 版屏幕共享服务。用法: bash start.sh [参数]
# 例如: bash start.sh                 # 读 screen-share.db（默认 0.0.0.0:5678）
#       bash start.sh --port 5680 --no-auth
set -e
cd "$(dirname "$0")"

if [ -f server.pid ]; then
  oldpid="$(cat server.pid 2>/dev/null || true)"
  if [ -n "$oldpid" ] && tr '\0' ' ' < "/proc/$oldpid/cmdline" 2>/dev/null | grep -q "screen-share-server"; then
    echo "屏幕共享服务已在运行 (PID $oldpid)，如需重启请先执行: bash stop.sh"
    exit 0
  fi
  rm -f server.pid
fi

if [ ! -x ./screen-share-server ]; then
  echo "未找到可执行文件，先编译…"
  bash build.sh
fi
# 首次运行会自动创建 screen-share.db（若存在旧 config.json 会自动导入并改名为 .bak）
exec ./screen-share-server "$@"
