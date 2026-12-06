#!/usr/bin/env bash
# Builds the macOS client: dist-client/TougeMom-<version>-macos.dmg holding
# 头歌妈妈.app, one universal program for Apple silicon and Intel Macs.
# Run on a Mac with Go, Node.js and the Xcode command line tools.
#
#   bash packaging/macos/build.sh
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
version="$(tr -d '[:space:]' < VERSION)"
commit="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

npm ci --ignore-scripts
npm run build

# Go 1.25 programs need macOS 12 or later.
export MACOSX_DEPLOYMENT_TARGET=12.0
for arch in arm64 amd64; do
  GOOS=darwin GOARCH="$arch" CGO_ENABLED=1 \
    go build -trimpath -tags bundle -ldflags "-s -w -X educoder-cli.Commit=$commit" -o "$work/TougeMom-$arch" ./cmd/client
done

app="$work/头歌妈妈.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create -output "$app/Contents/MacOS/TougeMom" "$work/TougeMom-arm64" "$work/TougeMom-amd64"

# The brand logo at every size macOS asks for.
iconset="$work/AppIcon.iconset"
mkdir -p "$iconset"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" web/assets/brand-logo.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size * 2))" "$((size * 2))" web/assets/brand-logo.png --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$app/Contents/Resources/AppIcon.icns"

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key><string>zh_CN</string>
  <key>CFBundleName</key><string>头歌妈妈</string>
  <key>CFBundleDisplayName</key><string>头歌妈妈</string>
  <key>CFBundleExecutable</key><string>TougeMom</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundleIdentifier</key><string>mom.touge.client</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundleVersion</key><string>$version</string>
  <key>LSMinimumSystemVersion</key><string>12.0</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.education</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSAppTransportSecurity</key>
  <dict>
    <!-- The window shows the service this program runs on 127.0.0.1. -->
    <key>NSAllowsLocalNetworking</key><true/>
  </dict>
</dict>
</plist>
PLIST

# Not notarized: the ad-hoc signature lets it run on Apple silicon, and the
# first launch needs the steps in the README.
codesign --force --deep --sign - "$app"

mkdir -p dist-client "$work/dmg"
cp -R "$app" "$work/dmg/"
ln -s /Applications "$work/dmg/Applications"
dmg="dist-client/TougeMom-$version-macos.dmg"
# hdiutil occasionally reports a busy resource on build machines.
for attempt in 1 2 3; do
  if hdiutil create -volname "头歌妈妈" -srcfolder "$work/dmg" -ov -format UDZO "$dmg"; then
    ls -l "$dmg"
    exit 0
  fi
  sleep 5
done
echo "hdiutil failed" >&2
exit 1
