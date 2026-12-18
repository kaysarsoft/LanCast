#!/usr/bin/env bash
# 停止 LanCast 局域网屏幕共享服务
cd "$(dirname "$0")"
pid="$(cat lancast.pid 2>/dev/null || true)"
if [ -n "$pid" ] && tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null | grep -q "lancast-server"; then
  kill "$pid" 2>/dev/null || true
  for _ in 1 2 3 4 5 6 7 8 9 10 11 12; do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.25
  done
  if kill -0 "$pid" 2>/dev/null; then kill -9 "$pid" 2>/dev/null || true; fi
  rm -f lancast.pid
  echo "LanCast 已停止 (PID $pid)"
else
  rm -f lancast.pid
  echo "LanCast 未在运行"
fi
