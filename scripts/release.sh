#!/usr/bin/env bash
# easywords 一键发版脚本
#
# 用法：
#   bash scripts/release.sh             # 版本号末位 +1，构建并发布到 GitHub Release
#   bash scripts/release.sh --dry-run   # 只预演，不改版本、不构建、不发布
#   bash scripts/release.sh --no-release # 构建并拷到桌面，但不发 Release
#
# 依赖：go（含 go tool nsgo）、gh（已登录，具备 repo 权限）
# 密钥：keys/keystore-password.txt、keys/updates-secret.txt（均不入库）
#
# 版本规则：形如 0.0.09，最后一段固定两位，每次发版 +1（0.0.09 → 0.0.10）。
set -euo pipefail

cd "$(dirname "$0")/.."

DRY_RUN=0
DO_RELEASE=1
for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --no-release) DO_RELEASE=0 ;;
    -h|--help) sed -n '2,13p' "$0"; exit 0 ;;
    *) echo "未知参数: $arg" >&2; exit 2 ;;
  esac
done

log() { printf '%s\n' "$*"; }
die() { printf '错误: %s\n' "$*" >&2; exit 1; }

command -v go >/dev/null 2>&1 || die "找不到 go"
command -v gh >/dev/null 2>&1 || die "找不到 gh（GitHub CLI）"

[ -f keys/keystore-password.txt ] || die "缺少 keys/keystore-password.txt（keystore 密码）"
[ -f keys/updates-secret.txt ] || die "缺少 keys/updates-secret.txt（更新清单私钥）"
[ -f keys/easywords-release.p12 ] || die "缺少 keys/easywords-release.p12（签名 keystore）"

# 读取仓库与当前版本
REPO=$(awk '/^release:/{f=1;next} f&&/^[[:space:]]+github:/{print $2;exit}' nsgo.yaml)
[ -n "$REPO" ] || die "nsgo.yaml 里没有 release.github"
CUR=$(awk '/^version:/{print $2;exit}' nsgo.yaml)
[ -n "$CUR" ] || die "nsgo.yaml 里没有 version"

IFS=. read -r MAJOR MINOR PATCH <<<"$CUR"
case "$PATCH" in
  [0-9][0-9]) ;;
  *) die "版本号末位必须是两位数字，当前为 '$CUR'" ;;
esac
NEXT=$(printf '%s.%s.%02d' "$MAJOR" "$MINOR" $((10#$PATCH + 1)))

log "仓库: $REPO"
log "版本: $CUR -> $NEXT"

if [ "$DRY_RUN" = 1 ]; then
  log "[dry-run] 将修改 nsgo.yaml 的 version，构建并发布 v$NEXT"
  exit 0
fi

# 版本号写回
sed -i "s/^version: .*/version: $NEXT/" nsgo.yaml
grep -q "^version: $NEXT$" nsgo.yaml || die "写回版本号失败"

export NSGO_KEYSTORE_PASSWORD="$(cat keys/keystore-password.txt)"
export NSGO_UPDATES_KEY="$(cat keys/updates-secret.txt)"

log "开始构建（正式签名 + 更新清单签名）"
go tool nsgo build

APK="dist/releases/easywords-$NEXT-android-arm64.apk"
EXE="dist/releases/easywords-$NEXT-windows-x64-setup.exe"
[ -f "$APK" ] || die "构建产物缺失: $APK"
[ -f "$EXE" ] || die "构建产物缺失: $EXE"
[ -f dist/releases/nsgo-update.yaml ] || die "缺少 dist/releases/nsgo-update.yaml"

# 拷到桌面
DESKTOP=""
if [ -n "${USERPROFILE:-}" ] && [ -d "$USERPROFILE/Desktop" ]; then
  DESKTOP="$USERPROFILE/Desktop"
elif [ -d "$HOME/Desktop" ]; then
  DESKTOP="$HOME/Desktop"
fi
if [ -n "$DESKTOP" ]; then
  cp "$APK" "$DESKTOP/"
  # 清掉桌面上旧版本的 APK，避免装错
  for old in "$DESKTOP"/easywords-*-android-arm64.apk; do
    [ -e "$old" ] || continue
    [ "$old" = "$DESKTOP/easywords-$NEXT-android-arm64.apk" ] || rm -f "$old"
  done
  log "已复制到桌面: $DESKTOP"
fi

SHA=$(sha256sum "$APK" | awk '{print $1}')
log "APK: $APK"
log "SHA-256: $SHA"

if [ "$DO_RELEASE" = 1 ]; then
  command -v gh >/dev/null 2>&1 || die "找不到 gh，无法发布"
  ASSETS=(
    "dist/releases/easywords-$NEXT-android-arm64.apk"
    "dist/releases/easywords-$NEXT-android-arm64.apk.sha256"
    "dist/releases/easywords-$NEXT-windows-x64-setup.exe"
    "dist/releases/easywords-$NEXT-windows-x64-setup.exe.sha256"
    "dist/releases/nsgo-update.yaml"
    "dist/releases/nsgo-update.yaml.sha256"
    "dist/releases/appcast-android_arm64.xml"
    "dist/releases/appcast-android_arm64.xml.sha256"
    "dist/releases/appcast-windows_x64.xml"
    "dist/releases/appcast-windows_x64.xml.sha256"
    "dist/releases/install.sh"
    "dist/releases/install.ps1"
  )
  for a in "${ASSETS[@]}"; do
    [ -f "$a" ] || die "发布资产缺失: $a"
  done
  log "发布 GitHub Release v$NEXT"
  gh release create "v$NEXT" --repo "$REPO" --title "easywords $NEXT" \
    --notes "easywords $NEXT" "${ASSETS[@]}"
  log "发布完成: https://github.com/$REPO/releases/tag/v$NEXT"
fi

log "完成。手机下载页: 见 README 或局域网服务；应用内可在设置页「检查更新」升级。"
