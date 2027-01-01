#!/usr/bin/env bash
# Build on macOS. Keep each cgo link native to the selected SDK architecture.
set -euo pipefail
stage=$1
version=$2
tags=$3
flags=$4
app="$stage/TokenSaver.app"
contents="$app/Contents"
resources="$contents/Resources"
icons="$stage/TokenSaver.iconset"
archive="dist/tokensaver-desktop_${version}_darwin_universal.zip"
mkdir -p "$contents/MacOS" "$resources" "$icons"

export CGO_ENABLED=1 GOOS=darwin MACOSX_DEPLOYMENT_TARGET=13.0
# Include the target in Go's cgo cache key as well as the linker environment.
export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
for arch in amd64 arm64; do
    GOARCH=$arch go -C desktop build -trimpath -tags "$tags" -ldflags "$flags" -o "$stage/$arch" .
done
lipo -create "$stage/amd64" "$stage/arm64" -output "$contents/MacOS/tokensaver"
lipo "$contents/MacOS/tokensaver" -verify_arch x86_64 arm64

for size in 16 32 128 256 512; do
    sips -z "$size" "$size" assets/icon.png --out "$icons/icon_${size}x${size}.png" >/dev/null
    double=$((size * 2))
    sips -z "$double" "$double" assets/icon.png --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$icons" -o "$resources/TokenSaver.icns"
cp -R licenses "$resources/"
cp LICENSE THIRD_PARTY_NOTICES.md desktop/NOTICE.md desktop/THIRD_PARTY.txt "$resources/"

# Bundle versions are numeric, even for a prerelease such as 1.0.0-rc.1.
number=${version%%[-+]*}
[[ $number =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 1
cat > "$contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key><string>dev.tokensaver.desktop</string>
  <key>CFBundleExecutable</key><string>tokensaver</string>
  <key>CFBundleName</key><string>TokenSaver</string>
  <key>CFBundleIconFile</key><string>TokenSaver.icns</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$number</string>
  <key>CFBundleVersion</key><string>$number</string>
  <key>LSMinimumSystemVersion</key><string>$MACOSX_DEPLOYMENT_TARGET</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
plutil -lint "$contents/Info.plist"
icon=$(plutil -extract CFBundleIconFile raw "$contents/Info.plist")
test -s "$resources/$icon"
iconutil -c iconset "$resources/$icon" -o "$stage/check.iconset"
test -s "$stage/check.iconset/icon_512x512@2x.png"
# Local integrity signature only. No Developer ID or notarization.
codesign --force --sign - --timestamp=none "$app"
codesign --verify --strict --all-architectures "$app"
ditto -c -k --keepParent "$app" "$stage/package.zip"
mv "$stage/package.zip" "$archive"
echo "$archive"
