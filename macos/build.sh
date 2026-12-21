#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $(uname -s) != Darwin ]]; then echo 'Run on macOS with Xcode Command Line Tools and Go 1.23+.' >&2; exit 1; fi
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
app="$work/Korg X5 Studio.app"
mkdir -p "$app/Contents/MacOS"
for arch in arm64 amd64; do
  GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -o "$work/core-$arch" .
done
xcrun lipo -create "$work/core-arm64" "$work/core-amd64" -output "$app/Contents/MacOS/korg-core"
xcrun clang -arch arm64 -arch x86_64 -mmacosx-version-min=12.0 -fobjc-arc -fblocks -O2 -framework Cocoa -framework CoreMIDI macos/Studio.m -o "$app/Contents/MacOS/KorgX5Studio"
cp macos/Info.plist "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"
# The GPL text ships with the app. Copy it before signing so the signature covers it.
mkdir -p "$app/Contents/Resources"
cp LICENSE "$app/Contents/Resources/LICENSE"
cp macos/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"
# Ad-hoc signature for local testing, not Developer ID signing/notarization.
codesign --force --sign - "$app/Contents/MacOS/korg-core"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
# The input file must come first: -verify_arch treats everything after it as architectures.
xcrun lipo "$app/Contents/MacOS/KorgX5Studio" -verify_arch arm64 x86_64
xcrun lipo "$app/Contents/MacOS/korg-core" -verify_arch arm64 x86_64
"$app/Contents/MacOS/korg-core" inspect /nonexistent.x5 | grep -q '"error"'
# ditto preserves the .app layout and executable permissions.
ditto -c -k --sequesterRsrc --keepParent "$app" dist/Korg-X5-Studio-macOS-universal-preview.zip
printf 'Built %s\n' 'dist/Korg-X5-Studio-macOS-universal-preview.zip'
