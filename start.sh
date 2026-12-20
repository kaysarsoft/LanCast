#!/usr/bin/env bash
# 后台常驻启动 LanCast 局域网屏幕共享服务，关闭终端不影响运行
# 用法: bash start.sh [服务参数] [--fg]
#   bash start.sh                    # 后台启动（读 lancast.db，默认 0.0.0.0:5678）
#   bash start.sh --port 5680        # 后台启动并指定端口
#   bash start.sh --fg               # 前台运行（仅调试用，关闭终端会退出）
set -e
cd "$(dirname "$0")"

FG=0
args=()
for a in "$@"; do
  case "$a" in
    --fg|--foreground) FG=1 ;;
    *) args+=("$a") ;;
  esac
done

# 已由 systemd 托管时避免重复启动占用端口
if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet lancast 2>/dev/null; then
  echo "LanCast 已由系统服务运行中，请使用 sudo lancast stop 或 sudo lancast restart 管理"
  exit 0
fi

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
if [ "$FG" = "1" ]; then
  exec ./lancast-server "${args[@]}"
fi

if command -v setsid >/dev/null 2>&1; then
  setsid nohup ./lancast-server "${args[@]}" </dev/null >>lancast.log 2>&1 &
else
  nohup ./lancast-server "${args[@]}" </dev/null >>lancast.log 2>&1 &
fi
pid=$!
echo "$pid" > lancast.pid
sleep 1
if ! kill -0 "$pid" 2>/dev/null; then
  rm -f lancast.pid
  echo "LanCast 启动失败，请查看日志：$(pwd)/lancast.log" >&2
  exit 1
fi
echo "LanCast 已后台启动 (PID $pid)，关闭终端不影响运行"
echo "日志：$(pwd)/lancast.log    停止：bash stop.sh"
