#!/usr/bin/env bash
# 启动 LanCast 局域网屏幕共享服务。用法: bash start.sh [参数]
# 例如: bash start.sh                 # 读 lancast.db（默认 0.0.0.0:5678）
#       bash start.sh --port 5680 --no-auth
set -e
cd "$(dirname "$0")"

if [ -f lancast.pid ]; then
  oldpid="$(cat lancast.pid 2>/dev/null || true)"
  if [ -n "$oldpid" ] && tr '\0' ' ' < "/proc/$oldpid/cmdline" 2>/dev/null | grep -q "lancast-server"; then
    echo "LanCast 已在运行 (PID $oldpid)，如需重启请先执行: bash stop.sh"
    exit 0
  fi
  rm -f lancast.pid
fi

if [ ! -x ./lancast-server ]; then
  echo "未找到可执行文件，先编译…"
  bash build.sh
fi
# 首次运行会自动创建 lancast.db（若存在旧 config.json 会自动导入并改名为 .bak）
exec ./lancast-server "$@"
