#!/usr/bin/env bash
###############################################################################
#
# LanCast Release 发布脚本
#
# 功能：读取版本号 → 创建/更新 Gitee 与 GitHub 的 Release → 上传四个平台安装包附件
#
# 四个附件（放在同一目录，默认依次查找 dist/release、dist、仓库根目录）：
#   lancast-linux-amd64.tar.gz
#   lancast-linux-arm64.tar.gz
#   lancast-windows-amd64.zip
#   lancast-windows-arm64.zip
#
# 环境变量：
#   GITHUB_TOKEN（或 GH_TOKEN）  GitHub 个人访问令牌（需对仓库有 Contents 读写权限）
#   GITEE_TOKEN                  Gitee 私人令牌（需 projects / 仓库读写权限）
#
# 仓库：
#   https://gitee.com/kaysarsoft/LanCast
#   https://github.com/kaysarsoft/LanCast
#
###############################################################################

set -u

OWNER="kaysarsoft"
REPO="LanCast"
GH_WEB="https://github.com/${OWNER}/${REPO}"
GT_WEB="https://gitee.com/${OWNER}/${REPO}"

# 接口地址（可用环境变量覆盖，便于代理或测试）
GH_API_BASE="${GH_API_BASE:-https://api.github.com}"
GH_UPLOAD_BASE="${GH_UPLOAD_BASE:-https://uploads.github.com}"
GITEE_API_BASE="${GITEE_API_BASE:-https://gitee.com/api/v5}"

ASSETS=(
  "lancast-linux-amd64.tar.gz"
  "lancast-linux-arm64.tar.gz"
  "lancast-windows-amd64.zip"
  "lancast-windows-arm64.zip"
)

info() { echo "==> $*"; }
warn() { echo "警告：$*" >&2; }
die()  { echo "错误：$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
用法: bash scripts/release.sh [选项]

发布 LanCast 新版本：创建/更新 Gitee 与 GitHub 的 Release，并上传四个平台安装包附件。
  - 版本号默认读取 internal/conf/const.go 的 Version；标签默认 v<版本号>（如 v1.0.0）。
  - 默认同时发布到 GitHub 与 Gitee；只配置了其中一个令牌时自动跳过另一个。
  - 已存在同名 Release 时会更新标题/说明，并替换同名附件，可安全重跑。

选项:
  --assets-dir DIR     四个安装包所在目录（默认依次查找 dist/release、dist、仓库根目录）
  --tag TAG            指定 Release 标签（默认 v<版本号>）
  --branch BRANCH      Release 指向的分支（默认 master）
  --notes-file FILE    发布说明 Markdown 文件（默认自动生成，包含附件表与 SHA256）
  --only TARGET        只发布到 github 或 gitee
  --prerelease         标记为预发布
  --dry-run            只做检查和打印计划，不发送任何网络请求
  -y, --yes            跳过发布前确认（包括“银河麒麟 ARM 真机已实测”人工确认）
  -h, --help           显示本帮助

环境变量:
  GITHUB_TOKEN / GH_TOKEN   GitHub 个人访问令牌
  GITEE_TOKEN               Gitee 私人令牌

示例:
  GITHUB_TOKEN=... GITEE_TOKEN=... bash scripts/release.sh --assets-dir dist/release
  bash scripts/release.sh --dry-run --assets-dir ./release
  GITHUB_TOKEN=... bash scripts/release.sh --only github -y
EOF
}

# ---------------- 参数解析 ----------------
VERSION_ARG=""
TAG_ARG=""
BRANCH="master"
ASSETS_DIR_ARG=""
NOTES_FILE=""
ONLY=""
PRERELEASE="false"
DRY_RUN=0
ASSUME_YES=0

while [ $# -gt 0 ]; do
  case "$1" in
    --assets-dir) [ $# -ge 2 ] || die "--assets-dir 缺少参数"; ASSETS_DIR_ARG="$2"; shift 2 ;;
    --tag)        [ $# -ge 2 ] || die "--tag 缺少参数"; TAG_ARG="$2"; shift 2 ;;
    --branch)     [ $# -ge 2 ] || die "--branch 缺少参数"; BRANCH="$2"; shift 2 ;;
    --notes-file) [ $# -ge 2 ] || die "--notes-file 缺少参数"; NOTES_FILE="$2"; shift 2 ;;
    --only)       [ $# -ge 2 ] || die "--only 缺少参数"; ONLY="$2"; shift 2 ;;
    --version)    [ $# -ge 2 ] || die "--version 缺少参数"; VERSION_ARG="$2"; shift 2 ;;
    --prerelease) PRERELEASE="true"; shift ;;
    --dry-run)    DRY_RUN=1; shift ;;
    -y|--yes)     ASSUME_YES=1; shift ;;
    -h|--help)    usage; exit 0 ;;
    *) die "未知参数：$1（用 --help 查看用法）" ;;
  esac
done

case "$ONLY" in
  ""|github|gitee) ;;
  *) die "--only 只支持 github 或 gitee" ;;
esac

# ---------------- 基础检查 ----------------
command -v curl >/dev/null 2>&1 || die "未找到 curl 命令"

PY="$(command -v python3 2>/dev/null || true)"
[ -n "$PY" ] || PY="$(command -v python 2>/dev/null || true)"
[ -n "$PY" ] || die "需要 python3 或 python 来解析 JSON 与处理文件"
if ! "$PY" -c 'import sys; sys.exit(0 if sys.version_info[0] >= 3 else 1)' >/dev/null 2>&1; then
  die "需要 Python 3（当前：$PY）"
fi
export PYTHONUTF8=1
export PYTHONIOENCODING=utf-8

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

TMP_DIR="$(mktemp -d 2>/dev/null || mktemp -d -t lancast-release)"
if TMP_WIN="$(cd "$TMP_DIR" 2>/dev/null && pwd -W 2>/dev/null)"; then
  TMP_DIR="$TMP_WIN"
fi
trap 'rm -rf "$TMP_DIR"' EXIT
RESP_FILE="$TMP_DIR/resp.json"
BODY_FILE="$TMP_DIR/notes.md"
CHECKSUMS_FILE="$TMP_DIR/checksums.txt"

# ---------------- 版本号与标签 ----------------
if [ -z "$VERSION_ARG" ]; then
  VERSION_ARG="$(sed -n 's/^[[:space:]]*Version[[:space:]]*=[[:space:]]*"\([^"]*\)".*/\1/p' \
    "$ROOT/internal/conf/const.go" | head -n 1)"
fi
[ -n "$VERSION_ARG" ] || die "无法读取版本号，请检查 internal/conf/const.go 的 Version 或用 --version 指定"
printf '%s' "$VERSION_ARG" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$' \
  || die "版本号格式无效：$VERSION_ARG（应类似 1.0.0）"

TAG="${TAG_ARG:-v$VERSION_ARG}"
case "$TAG" in
  *[[:space:]]*) die "标签不能包含空白：$TAG" ;;
esac
if [ "$TAG" != "v$VERSION_ARG" ]; then
  warn "标签 $TAG 与代码中的版本号 v$VERSION_ARG 不一致；如非有意，请先修改 internal/conf/const.go 的 Version"
fi

RELEASE_NAME="LanCast $TAG"

# ---------------- 查找并校验附件 ----------------
abs_path() {
  if command -v cygpath >/dev/null 2>&1; then
    (cd "$1" && { pwd -W 2>/dev/null || pwd; })
  else
    (cd "$1" && pwd)
  fi
}

resolve_assets_dir() {
  local candidates=() dir f ok
  if [ -n "$ASSETS_DIR_ARG" ]; then
    candidates=("$ASSETS_DIR_ARG")
  else
    candidates=("$ROOT/dist/release" "$ROOT/dist" "$ROOT")
  fi
  for dir in "${candidates[@]}"; do
    [ -d "$dir" ] || continue
    ok=1
    for f in "${ASSETS[@]}"; do
      [ -f "$dir/$f" ] || { ok=0; break; }
    done
    if [ "$ok" = 1 ]; then
      abs_path "$dir"
      return 0
    fi
  done
  return 1
}

ASSETS_DIR="$(resolve_assets_dir)" || die "未找到完整的四个安装包。请从 GitHub Actions 下载并解压出以下文件放到同一目录（建议 dist/release），或用 --assets-dir 指定：
  - lancast-linux-amd64.tar.gz
  - lancast-linux-arm64.tar.gz
  - lancast-windows-amd64.zip
  - lancast-windows-arm64.zip"

file_size() { "$PY" - "$1" <<'PY'
import os, sys
print(os.path.getsize(sys.argv[1]))
PY
}

file_size_h() { "$PY" - "$1" <<'PY'
import os, sys
n = os.path.getsize(sys.argv[1])
print("%.2f MB" % (n / 1048576.0))
PY
}

file_sha256() { "$PY" - "$1" <<'PY'
import hashlib, sys
h = hashlib.sha256()
with open(sys.argv[1], "rb") as f:
    for chunk in iter(lambda: f.read(1048576), b""):
        h.update(chunk)
print(h.hexdigest())
PY
}

: > "$CHECKSUMS_FILE"
for a in "${ASSETS[@]}"; do
  p="$ASSETS_DIR/$a"
  [ -f "$p" ] || die "附件不存在：$p"
  [ "$(file_size "$p")" -gt 0 ] || die "附件为空文件：$p"
  printf '%s  %s\n' "$(file_sha256 "$p")" "$a" >> "$CHECKSUMS_FILE"
done

# ---------------- 发布说明 ----------------
if [ -n "$NOTES_FILE" ]; then
  [ -f "$NOTES_FILE" ] || die "发布说明文件不存在：$NOTES_FILE"
  cp "$NOTES_FILE" "$BODY_FILE" || die "无法读取发布说明：$NOTES_FILE"
else
  {
    cat <<EOF
## LanCast $TAG

局域网屏幕共享（多端模式）：把 Windows / Linux 本机画面实时共享给同一局域网内的电脑、手机、平板浏览器（Linux 另支持共享系统声音）。

### 下载安装包

| 平台 | 架构 | 附件 |
| --- | --- | --- |
| Linux | x86_64（amd64） | \`lancast-linux-amd64.tar.gz\` |
| Linux | ARM64（aarch64，含银河麒麟 ARM） | \`lancast-linux-arm64.tar.gz\` |
| Windows | x64（amd64） | \`lancast-windows-amd64.zip\` |
| Windows | ARM64 | \`lancast-windows-arm64.zip\` |

### SHA256 校验和

\`\`\`text
EOF
    cat "$CHECKSUMS_FILE"
    cat <<'EOF'
```

### 安装说明

- Linux 一键安装（银河麒麟 / Ubuntu / Debian，需 systemd 与 X11 桌面）：
  `curl -fsSL "https://gitee.com/kaysarsoft/LanCast/raw/master/install.sh" -o install.sh && sudo bash install.sh`
- Windows 解压后双击 `start_lancast.vbs` 启动、`stop_lancast.vbs` 停止。
- 观看页 `http://<本机IP>:5678/`，后台 `http://<本机IP>:5678/admin`，详细步骤见仓库 README「安装教程」。

- Gitee 仓库：https://gitee.com/kaysarsoft/LanCast
- GitHub 仓库：https://github.com/kaysarsoft/LanCast

客户端启动后会自动检查最新版本。
EOF
  } > "$BODY_FILE"
fi
[ -s "$BODY_FILE" ] || die "发布说明内容为空"

# ---------------- 令牌与目标平台 ----------------
GH_TOKEN="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
GT_TOKEN="${GITEE_TOKEN:-}"
PUBLISH_GH=0
PUBLISH_GT=0
if [ "$ONLY" = "github" ]; then
  PUBLISH_GH=1
elif [ "$ONLY" = "gitee" ]; then
  PUBLISH_GT=1
else
  [ -n "$GH_TOKEN" ] && PUBLISH_GH=1
  [ -n "$GT_TOKEN" ] && PUBLISH_GT=1
fi

TARGET_SUMMARY=""
[ "$PUBLISH_GH" = 1 ] && TARGET_SUMMARY="GitHub"
if [ "$PUBLISH_GT" = 1 ]; then
  TARGET_SUMMARY="${TARGET_SUMMARY:+$TARGET_SUMMARY + }Gitee"
fi

# ---------------- dry-run ----------------
if [ "$DRY_RUN" = 1 ]; then
  info "[dry-run] LanCast Release 发布计划"
  echo "  版本号：$VERSION_ARG"
  echo "  标签：$TAG"
  echo "  Release 标题：$RELEASE_NAME"
  echo "  目标分支：$BRANCH"
  echo "  预发布：$PRERELEASE"
  echo "  附件目录：$ASSETS_DIR"
  for a in "${ASSETS[@]}"; do
    printf '    - %-32s %8s  sha256 %s\n' "$a" "$(file_size_h "$ASSETS_DIR/$a")" \
      "$(awk -v n="$a" '$2 == n { print $1 }' "$CHECKSUMS_FILE")"
  done
  if [ -n "$TARGET_SUMMARY" ]; then
    echo "  发布平台：$TARGET_SUMMARY"
  else
    echo "  发布平台：未检测到令牌（需设置 GITHUB_TOKEN / GITEE_TOKEN，或用 --only 指定）"
  fi
  if [ "$PUBLISH_GH" = 1 ] && [ -z "$GH_TOKEN" ]; then
    echo "  提示：未设置 GITHUB_TOKEN / GH_TOKEN，实际发布会失败"
  fi
  if [ "$PUBLISH_GT" = 1 ] && [ -z "$GT_TOKEN" ]; then
    echo "  提示：未设置 GITEE_TOKEN，实际发布会失败"
  fi
  echo
  echo "  ---- 发布说明预览 ----"
  sed 's/^/  /' "$BODY_FILE"
  echo
  info "[dry-run] 未发送任何网络请求"
  exit 0
fi

if [ "$PUBLISH_GH" = 0 ] && [ "$PUBLISH_GT" = 0 ]; then
  die "未设置任何令牌：请设置 GITHUB_TOKEN / GH_TOKEN 和/或 GITEE_TOKEN（或用 --only 指定平台）"
fi
if [ "$PUBLISH_GH" = 1 ] && [ -z "$GH_TOKEN" ]; then
  die "发布到 GitHub 需要设置 GITHUB_TOKEN 或 GH_TOKEN"
fi
if [ "$PUBLISH_GT" = 1 ] && [ -z "$GT_TOKEN" ]; then
  die "发布到 Gitee 需要设置 GITEE_TOKEN"
fi

# ---------------- 交互确认 ----------------
if [ "$ASSUME_YES" != 1 ]; then
  [ -t 0 ] || die "当前不是交互终端，确认无误后请加 --yes 执行"
  echo
  echo "即将发布 LanCast $TAG 到：$TARGET_SUMMARY"
  echo "  附件目录：$ASSETS_DIR"
  for a in "${ASSETS[@]}"; do
    echo "    - $a（$(file_size_h "$ASSETS_DIR/$a")）"
  done
  echo
  echo "请确认："
  echo "  1) 代码已推送到 Gitee 并同步到 GitHub，目标分支 $BRANCH 包含本次版本；"
  echo "  2) 四个安装包已在银河麒麟 ARM 真机实测通过。"
  printf '输入 yes 继续：'
  read -r answer
  [ "$answer" = "yes" ] || die "已取消发布"
fi

# ---------------- 工具函数 ----------------
is_2xx() {
  case "$1" in
    2[0-9][0-9]) return 0 ;;
    *) return 1 ;;
  esac
}

resp_field() { # $1=json文件 $2=字段路径（如 id 或 browser_download_url）
  "$PY" - "$1" "$2" <<'PY'
import json, sys
try:
    with open(sys.argv[1], encoding="utf-8") as f:
        cur = json.load(f)
except Exception:
    cur = {}
for part in sys.argv[2].split("."):
    if isinstance(cur, dict):
        cur = cur.get(part)
    else:
        cur = None
        break
print("" if cur is None else cur)
PY
}

existing_asset_ids() { # $1=json文件（对象含 assets 数组，或直接是附件数组） $2=附件名
  "$PY" - "$1" "$2" <<'PY'
import json, sys
try:
    with open(sys.argv[1], encoding="utf-8") as f:
        d = json.load(f)
except Exception:
    sys.exit(0)
items = d if isinstance(d, list) else (d.get("assets") or [])
for a in items:
    if isinstance(a, dict) and a.get("name") == sys.argv[2] and a.get("id") is not None:
        print(a["id"])
PY
}

show_error_body() {
  if [ -s "$RESP_FILE" ]; then
    echo "    接口返回：$(head -c 600 "$RESP_FILE" 2>/dev/null)"
  fi
}

build_gh_payload() { # $1=输出文件 $2=create|update
  "$PY" - "$BODY_FILE" "$TAG" "$BRANCH" "$RELEASE_NAME" "$PRERELEASE" "$1" "$2" <<'PY'
import json, sys
body_file, tag, branch, name, prerelease, out, mode = sys.argv[1:8]
with open(body_file, encoding="utf-8") as f:
    body = f.read()
d = {"name": name, "body": body, "prerelease": prerelease == "true"}
if mode == "create":
    d["tag_name"] = tag
    d["target_commitish"] = branch
    d["draft"] = False
with open(out, "w", encoding="utf-8") as f:
    json.dump(d, f, ensure_ascii=False)
PY
}

github_api() { # $1=方法 $2=路径（/releases 等），其余参数透传给 curl
  local method="$1" path="$2"
  shift 2
  curl -sS --connect-timeout 20 --max-time 120 -X "$method" \
    -H "Authorization: Bearer $GH_TOKEN" \
    -H "Accept: application/vnd.github+json" \
    -H "X-GitHub-Api-Version: 2022-11-28" \
    -H "User-Agent: LanCast-Release" \
    -o "$RESP_FILE" -w '%{http_code}' \
    "$@" "${GH_API_BASE}/repos/${OWNER}/${REPO}${path}"
}

# ---------------- 发布 GitHub ----------------
publish_github() {
  local status rel_id exists=0 a ids id url upload_status

  info "GitHub：查询 Release $TAG"
  status="$(github_api GET "/releases/tags/$TAG")"
  if [ "$status" = "200" ]; then
    exists=1
    rel_id="$(resp_field "$RESP_FILE" id)"
    [ -n "$rel_id" ] || { echo "错误：GitHub 返回的 Release 缺少 id"; show_error_body; return 1; }
    echo "    已存在 Release（id=$rel_id），更新标题、说明并替换同名附件"
    build_gh_payload "$TMP_DIR/gh-update.json" update
    status="$(github_api PATCH "/releases/$rel_id" \
      -H "Content-Type: application/json" \
      --data-binary @"$TMP_DIR/gh-update.json")"
    if ! is_2xx "$status"; then
      echo "错误：更新 GitHub Release 失败（HTTP $status）"
      show_error_body
      return 1
    fi
  elif [ "$status" = "404" ]; then
    build_gh_payload "$TMP_DIR/gh-create.json" create
    status="$(github_api POST "/releases" \
      -H "Content-Type: application/json" \
      --data-binary @"$TMP_DIR/gh-create.json")"
    if ! is_2xx "$status"; then
      echo "错误：创建 GitHub Release 失败（HTTP $status）"
      show_error_body
      return 1
    fi
    rel_id="$(resp_field "$RESP_FILE" id)"
    [ -n "$rel_id" ] || { echo "错误：GitHub 返回的 Release 缺少 id"; show_error_body; return 1; }
    echo "    已创建 Release（id=$rel_id）"
  else
    echo "错误：查询 GitHub Release 失败（HTTP $status）"
    show_error_body
    return 1
  fi

  # 读取当前 Release 以获取已有附件列表
  status="$(github_api GET "/releases/$rel_id")"
  if ! is_2xx "$status"; then
    echo "错误：读取 GitHub Release 附件列表失败（HTTP $status）"
    show_error_body
    return 1
  fi
  cp "$RESP_FILE" "$TMP_DIR/gh-release.json"

  for a in "${ASSETS[@]}"; do
    ids="$(existing_asset_ids "$TMP_DIR/gh-release.json" "$a")"
    if [ -n "$ids" ]; then
      for id in $ids; do
        status="$(github_api DELETE "/releases/assets/$id")"
        if is_2xx "$status"; then
          echo "    已删除旧附件 $a（id=$id）"
        else
          echo "错误：删除 GitHub 旧附件 $a 失败（HTTP $status）"
          show_error_body
          return 1
        fi
      done
    fi

    echo "    上传 $a（$(file_size_h "$ASSETS_DIR/$a")）..."
    upload_status="$(curl -sS --connect-timeout 30 --max-time 1800 -X POST \
      -H "Authorization: Bearer $GH_TOKEN" \
      -H "Accept: application/vnd.github+json" \
      -H "X-GitHub-Api-Version: 2022-11-28" \
      -H "User-Agent: LanCast-Release" \
      -H "Content-Type: application/octet-stream" \
      --data-binary @"$ASSETS_DIR/$a" \
      -o "$RESP_FILE" -w '%{http_code}' \
      "${GH_UPLOAD_BASE}/repos/${OWNER}/${REPO}/releases/${rel_id}/assets?name=$a")"
    url="$(resp_field "$RESP_FILE" browser_download_url)"
    if is_2xx "$upload_status"; then
      [ -n "$url" ] || url="${GH_WEB}/releases/download/${TAG}/${a}"
      echo "    已上传：$url"
    else
      echo "错误：上传 GitHub 附件 $a 失败（HTTP $upload_status）"
      show_error_body
      return 1
    fi
  done

  GH_RELEASE_OK=1
  return 0
}

# ---------------- 发布 Gitee ----------------
publish_gitee() {
  local status rel_id exists=0 a ids id url upload_status

  info "Gitee：查询 Release $TAG"
  status="$(curl -sS --connect-timeout 20 --max-time 60 -G \
    --data-urlencode "access_token=$GT_TOKEN" \
    -o "$RESP_FILE" -w '%{http_code}' \
    "${GITEE_API_BASE}/repos/${OWNER}/${REPO}/releases/tags/${TAG}")"
  if [ "$status" = "200" ]; then
    exists=1
    rel_id="$(resp_field "$RESP_FILE" id)"
    [ -n "$rel_id" ] || { echo "错误：Gitee 返回的 Release 缺少 id"; show_error_body; return 1; }
    echo "    已存在 Release（id=$rel_id），更新标题、说明并替换同名附件"
    status="$(curl -sS --connect-timeout 20 --max-time 120 -X PATCH \
      --data-urlencode "access_token=$GT_TOKEN" \
      --data-urlencode "tag_name=$TAG" \
      --data-urlencode "target_commitish=$BRANCH" \
      --data-urlencode "name=$RELEASE_NAME" \
      --data-urlencode "body@$BODY_FILE" \
      --data-urlencode "prerelease=$PRERELEASE" \
      -o "$RESP_FILE" -w '%{http_code}' \
      "${GITEE_API_BASE}/repos/${OWNER}/${REPO}/releases/${rel_id}")"
    if ! is_2xx "$status"; then
      echo "错误：更新 Gitee Release 失败（HTTP $status）"
      show_error_body
      return 1
    fi
  elif [ "$status" = "404" ]; then
    status="$(curl -sS --connect-timeout 20 --max-time 120 -X POST \
      --data-urlencode "access_token=$GT_TOKEN" \
      --data-urlencode "tag_name=$TAG" \
      --data-urlencode "target_commitish=$BRANCH" \
      --data-urlencode "name=$RELEASE_NAME" \
      --data-urlencode "body@$BODY_FILE" \
      --data-urlencode "prerelease=$PRERELEASE" \
      -o "$RESP_FILE" -w '%{http_code}' \
      "${GITEE_API_BASE}/repos/${OWNER}/${REPO}/releases")"
    if ! is_2xx "$status"; then
      echo "错误：创建 Gitee Release 失败（HTTP $status）"
      show_error_body
      return 1
    fi
    rel_id="$(resp_field "$RESP_FILE" id)"
    [ -n "$rel_id" ] || { echo "错误：Gitee 返回的 Release 缺少 id"; show_error_body; return 1; }
    echo "    已创建 Release（id=$rel_id）"
  else
    echo "错误：查询 Gitee Release 失败（HTTP $status）"
    show_error_body
    return 1
  fi

  # 读取附件列表（Gitee 用独立接口返回附件数组）
  status="$(curl -sS --connect-timeout 20 --max-time 60 -G \
    --data-urlencode "access_token=$GT_TOKEN" \
    -o "$RESP_FILE" -w '%{http_code}' \
    "${GITEE_API_BASE}/repos/${OWNER}/${REPO}/releases/${rel_id}/attach_files")"
  if ! is_2xx "$status"; then
    echo "错误：读取 Gitee Release 附件列表失败（HTTP $status）"
    show_error_body
    return 1
  fi
  cp "$RESP_FILE" "$TMP_DIR/gt-release.json"

  for a in "${ASSETS[@]}"; do
    ids="$(existing_asset_ids "$TMP_DIR/gt-release.json" "$a")"
    if [ -n "$ids" ]; then
      for id in $ids; do
        status="$(curl -sS --connect-timeout 20 --max-time 60 -X DELETE -G \
          --data-urlencode "access_token=$GT_TOKEN" \
          -o "$RESP_FILE" -w '%{http_code}' \
          "${GITEE_API_BASE}/repos/${OWNER}/${REPO}/releases/${rel_id}/attach_files/${id}")"
        if is_2xx "$status"; then
          echo "    已删除旧附件 $a（id=$id）"
        else
          echo "错误：删除 Gitee 旧附件 $a 失败（HTTP $status）"
          show_error_body
          return 1
        fi
      done
    fi

    echo "    上传 $a（$(file_size_h "$ASSETS_DIR/$a")）..."
    upload_status="$(curl -sS --connect-timeout 30 --max-time 1800 -X POST \
      -F "access_token=$GT_TOKEN" \
      -F "file=@$ASSETS_DIR/$a" \
      -o "$RESP_FILE" -w '%{http_code}' \
      "${GITEE_API_BASE}/repos/${OWNER}/${REPO}/releases/${rel_id}/attach_files")"
    url="$(resp_field "$RESP_FILE" browser_download_url)"
    if is_2xx "$upload_status"; then
      [ -n "$url" ] || url="${GT_WEB}/releases/download/${TAG}/${a}"
      echo "    已上传：$url"
    else
      echo "错误：上传 Gitee 附件 $a 失败（HTTP $upload_status）"
      show_error_body
      return 1
    fi
  done

  GT_RELEASE_OK=1
  return 0
}

# ---------------- 执行 ----------------
echo "LanCast Release 发布：$TAG（$VERSION_ARG）"
echo "附件目录：$ASSETS_DIR"
echo "发布平台：$TARGET_SUMMARY"
echo

FAILED=0
GH_RELEASE_OK=0
GT_RELEASE_OK=0

if [ "$PUBLISH_GH" = 1 ]; then
  publish_github || FAILED=1
  echo
fi
if [ "$PUBLISH_GT" = 1 ]; then
  publish_gitee || FAILED=1
  echo
fi

if [ "$FAILED" = 0 ]; then
  info "发布完成：LanCast $TAG"
  if [ "$GH_RELEASE_OK" = 1 ]; then echo "  GitHub：${GH_WEB}/releases/tag/${TAG}"; fi
  if [ "$GT_RELEASE_OK" = 1 ]; then echo "  Gitee ：${GT_WEB}/releases/tag/${TAG}"; fi
  exit 0
else
  echo "部分平台发布失败，请查看上面的错误信息；修复后可直接重新执行本脚本（会更新已有 Release 并替换同名附件）。" >&2
  exit 1
fi
