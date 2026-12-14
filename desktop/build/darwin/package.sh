#!/usr/bin/env bash
# Builds the macOS client into desktop/bin: TougeMom-<version>-macos.dmg with
# 头歌妈妈.app, one universal program for Apple silicon and Intel Macs running
# macOS 13 or later, and TougeMom-<version>-macos.zip with the same app, which
# the in-app update swaps in (desktop/update). Run on a Mac with Go, Node.js,
# the Xcode command line tools and the Wails CLI:
#
#   go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
#   bash desktop/build/darwin/package.sh
set -euo pipefail

desktop="$(cd "$(dirname "$0")/../.." && pwd)"
root="$(dirname "$desktop")"
assets="$desktop/build/darwin"
version="$(tr -d '[:space:]' < "$root/VERSION")"
commit="$(git -C "$root" rev-parse --short HEAD)"
bin="$desktop/bin"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# The interface the program carries (-tags bundle): the client's, ui/dist.
(cd "$root" && npm ci --ignore-scripts && npm run ui:build)

# The icon, made from the brand logo.
wails3 generate icons -input "$root/web/assets/brand-logo.png" \
  -macfilename "$work/icons.icns" -windowsfilename "$work/icon.ico"

# Go 1.27 programs need macOS 13 or later.
export GOOS=darwin CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0
export CGO_CFLAGS=-mmacosx-version-min=13.0 CGO_LDFLAGS=-mmacosx-version-min=13.0
for arch in arm64 amd64; do
  GOARCH="$arch" go -C "$desktop" build -tags production,bundle -trimpath -buildvcs=false \
    -ldflags "-s -w -X educoder-cli.Commit=$commit" -o "$work/TougeMom-$arch" .
done

app="$work/头歌妈妈.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create -output "$app/Contents/MacOS/TougeMom" "$work/TougeMom-arm64" "$work/TougeMom-amd64"
cp "$work/icons.icns" "$app/Contents/Resources/icons.icns"
cp "$assets/Info.plist" "$app/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"

# Not notarized: the ad-hoc signature lets it run on Apple silicon, and the
# first launch needs the steps in the README.
xattr -cr "$app"
codesign --force --deep --sign - "$app"
codesign --verify --deep --strict "$app"

# The update: the app alone at the top of the zip, as Wails' updater unpacks
# it; ditto keeps the bundle's links, modes and signature.
mkdir -p "$bin"
ditto -c -k --sequesterRsrc --keepParent "$app" "$bin/TougeMom-$version-macos.zip"
ls -l "$bin/TougeMom-$version-macos.zip"

mkdir -p "$bin" "$work/dmg"
cp -R "$app" "$work/dmg/"
ln -s /Applications "$work/dmg/Applications"
dmg="$bin/TougeMom-$version-macos.dmg"
# hdiutil now and then reports a busy resource on build machines.
for attempt in 1 2 3; do
  if hdiutil create -volname "头歌妈妈" -srcfolder "$work/dmg" -ov -format UDZO "$dmg"; then
    ls -l "$dmg"
    exit 0
  fi
  sleep 5
done
echo "hdiutil failed" >&2
exit 1
