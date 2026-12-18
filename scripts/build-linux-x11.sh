#!/usr/bin/env bash
# 交叉编译带 X11/CGO 抓屏实现的 Linux 二进制（amd64 / arm64）。
#
# 特点：
#   - 使用 zig cc 作为交叉 C 编译器，目标 glibc 固定为 2.28，兼容银河麒麟 V10 SP1 等老系统；
#   - 自动从 Debian buster 归档下载 X11 开发头文件与 libX11（无需在构建机安装 libx11-dev）；
#   - 编译后检查 ELF 动态依赖里的 GLIBC 符号版本，超过 2.28 直接失败。
#
# 用法：
#   scripts/build-linux-x11.sh amd64 [输出文件]
#   scripts/build-linux-x11.sh arm64 [输出文件]
#
# 依赖：go（1.25+）、zig（通过 ZIG 环境变量指定或已在 PATH 中）、curl、python3/python。
set -euo pipefail

ARCH="${1:-}"
case "$ARCH" in
  amd64)
    ZIG_TARGET="x86_64-linux-gnu.2.28"
    LIBDIR="x86_64-linux-gnu"
    ELF_MACHINE="62"
    ;;
  arm64)
    ZIG_TARGET="aarch64-linux-gnu.2.28"
    LIBDIR="aarch64-linux-gnu"
    ELF_MACHINE="183"
    ;;
  *)
    echo "用法: $0 <amd64|arm64> [输出文件]" >&2
    exit 2
    ;;
esac

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${2:-$ROOT/dist/screen-share-server-linux-$ARCH}"
ZIG="${ZIG:-zig}"

if command -v cygpath >/dev/null 2>&1; then
  case "$ZIG" in /*) ZIG="$(cygpath -m "$ZIG")" ;; esac
fi
if ! "$ZIG" version >/dev/null 2>&1; then
  echo "错误: 未找到 zig，请安装 zig 或通过 ZIG=/path/to/zig 指定" >&2
  exit 1
fi

PYTHON_BIN="${PYTHON:-}"
if [ -z "$PYTHON_BIN" ]; then
  PYTHON_BIN="$(command -v python3 || command -v python || true)"
fi
if [ -z "$PYTHON_BIN" ]; then
  echo "错误: 需要 python3 或 python 用于解包与 ELF 校验" >&2
  exit 1
fi

WORK="$(mktemp -d)"
if command -v cygpath >/dev/null 2>&1; then
  WORK="$(cygpath -m "$WORK")"
fi
trap 'rm -rf "$WORK"' EXIT

BASE_URL="https://archive.debian.org/debian/pool/main"
fetch_deb() {
  local url="$1" name
  name="$(basename "$url")"
  echo "  下载 $name"
  curl -fsSL --retry 4 --retry-delay 2 --connect-timeout 20 -o "$WORK/$name" "$url"
}

echo "[$ARCH] 准备 Debian buster (glibc 2.28) X11 头文件与 libX11 …"
fetch_deb "$BASE_URL/libx/libx11/libx11-dev_1.6.7-1+deb10u2_${ARCH}.deb"
fetch_deb "$BASE_URL/libx/libx11/libx11-6_1.6.7-1+deb10u2_${ARCH}.deb"
fetch_deb "$BASE_URL/x/xorgproto/x11proto-dev_2018.4-4_all.deb"
fetch_deb "$BASE_URL/x/xtrans/xtrans-dev_1.3.5-1_all.deb"

"$PYTHON_BIN" - "$WORK" <<'PYEOF'
import io
import os
import sys
import tarfile

work = sys.argv[1]
dest = os.path.join(work, "sysroot")
for name in sorted(os.listdir(work)):
    if not name.endswith(".deb"):
        continue
    data = open(os.path.join(work, name), "rb").read()
    if data[:8] != b"!<arch>\n":
        raise SystemExit("不是合法的 deb 文件: " + name)
    pos = 8
    while pos < len(data):
        header = data[pos:pos + 60]
        pos += 60
        member = header[:16].decode("ascii", "replace").strip()
        size = int(header[48:58].decode("ascii").strip())
        content = data[pos:pos + size]
        pos += size + (size & 1)
        if member.startswith("data.tar"):
            tar = tarfile.open(fileobj=io.BytesIO(content), mode="r:*")
            tar.extractall(dest)
PYEOF

SYSROOT="$WORK/sysroot"
if command -v cygpath >/dev/null 2>&1; then
  SYSROOT="$(cygpath -m "$SYSROOT")"
fi

echo "[$ARCH] 交叉编译 (zig cc -target $ZIG_TARGET, CGO_ENABLED=1) …"
mkdir -p "$(dirname "$OUT")"
OUT="$(cd "$(dirname "$OUT")" && pwd)/$(basename "$OUT")"
(
  cd "$ROOT"
  CGO_ENABLED=1 GOOS=linux GOARCH="$ARCH" \
    CC="$ZIG cc -target $ZIG_TARGET" \
    CGO_CFLAGS="-isystem $SYSROOT/usr/include" \
    CGO_LDFLAGS="-L$SYSROOT/usr/lib/$LIBDIR" \
    go build -trimpath -ldflags "-s -w" -o "$OUT" .
)

echo "[$ARCH] 校验 ELF 架构与 glibc 符号版本 …"
"$PYTHON_BIN" - "$OUT" "$ELF_MACHINE" <<'PYEOF'
import re
import struct
import sys

path, want_machine = sys.argv[1], int(sys.argv[2])
data = open(path, "rb").read()
if data[:4] != b"\x7fELF" or data[4] != 2 or data[5] != 1:
    raise SystemExit("错误: 输出不是 64 位小端 ELF: " + path)
machine = struct.unpack_from("<H", data, 18)[0]
if machine != want_machine:
    raise SystemExit(f"错误: ELF 架构不匹配，期望 e_machine={want_machine}，实际 {machine}")
if b"XGetImage" not in data or b"libX11.so.6" not in data:
    raise SystemExit("错误: 产物缺少 X11/CGO 抓屏实现（不应是降级占位构建）")

def ver_key(v):
    return tuple(int(x) for x in v[len("GLIBC_"):].split("."))

versions = sorted(
    {m.group(0).decode() for m in re.finditer(rb"GLIBC_2\.\d+", data)},
    key=lambda v: ver_key(v),
)
higher = [v for v in versions if ver_key(v) > (2, 28)]
if higher:
    raise SystemExit("错误: 产物需要高于 glibc 2.28 的符号: " + ", ".join(higher))
print("  ELF 架构 OK，最高 GLIBC 需求:", versions[-1] if versions else "无", "大小:", len(data))
PYEOF

echo "[$ARCH] 构建完成: $OUT"
