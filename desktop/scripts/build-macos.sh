#!/bin/bash
set -euo pipefail

desktop_root="$(cd "$(dirname "$0")/.." && pwd)"
build_version="${1:-3.6.2-macos.1}"
bundle_version="${build_version%%-*}"
go_command="${PROXYSTUDIO_GO:-go}"

if [[ "$(uname -s)" != Darwin || "$(uname -m)" != arm64 ]]; then
  echo "此脚本需要在 Apple Silicon Mac 上运行。" >&2
  exit 1
fi
if [[ ! "$bundle_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ || ! "$build_version" =~ ^[0-9A-Za-z.+-]+$ ]]; then
  echo "版本应为 3.6.2 或 3.6.2-macos.1 这样的格式。" >&2
  exit 1
fi

cd "$desktop_root/frontend"
npm ci --ignore-scripts --no-fund --no-audit --registry=https://registry.npmjs.org
npm run check
npm run test:contract
npm run build

cd "$desktop_root"
bundle="$desktop_root/build/bin/ProxyStudio.app"
mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources"
export CGO_ENABLED=1 GOOS=darwin GOARCH=arm64
export MACOSX_DEPLOYMENT_TARGET=13.0
"$go_command" build -trimpath -tags desktop,production \
  -ldflags "-w -s -X main.version=$build_version" \
  -o "$bundle/Contents/MacOS/ProxyStudio" .

cp build/darwin/Info.plist "$bundle/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $bundle_version" "$bundle/Contents/Info.plist"
printf 'APPL????' > "$bundle/Contents/PkgInfo"

icon_temp="$(mktemp -d "${TMPDIR:-/tmp}/proxystudio-icons.XXXXXX")"
trap 'rm -rf "$icon_temp"' EXIT
mkdir "$icon_temp/appicon.iconset"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" build/appicon.png --out "$icon_temp/appicon.iconset/icon_${size}x${size}.png" >/dev/null
  double=$((size * 2))
  sips -z "$double" "$double" build/appicon.png --out "$icon_temp/appicon.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$icon_temp/appicon.iconset" -o "$bundle/Contents/Resources/appicon.icns"
plutil -lint "$bundle/Contents/Info.plist"
# Local ad-hoc signing permits local testing; distribution needs Developer ID and notarization.
codesign --force --sign - "$bundle"
codesign --verify --deep --strict "$bundle"
echo "已构建：$bundle"
