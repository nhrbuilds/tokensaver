#!/usr/bin/env bash
set -euo pipefail
stage=$1
version=$2
appdir=$stage/AppDir
share=$appdir/usr/share
mkdir -p "$appdir/usr/bin" "$share/applications" "$share/icons/hicolor/256x256/apps" "$share/doc/tokensaver"
mv "$stage/tokensaver" "$appdir/usr/bin/"
cp -R LICENSE THIRD_PARTY_NOTICES.md desktop/NOTICE.md desktop/THIRD_PARTY.txt licenses "$share/doc/tokensaver/"
rsvg-convert -w 256 -h 256 assets/icon.svg -o "$share/icons/hicolor/256x256/apps/tokensaver.png"
cp desktop/packaging/tokensaver.desktop "$share/applications/tokensaver.desktop"
ln -s usr/bin/tokensaver "$appdir/AppRun"
ln -s usr/share/applications/tokensaver.desktop "$appdir/tokensaver.desktop"
ln -s usr/share/icons/hicolor/256x256/apps/tokensaver.png "$appdir/tokensaver.png"
ln -s tokensaver.png "$appdir/.DirIcon"
desktop-file-validate "$appdir/tokensaver.desktop"
bash desktop/packaging/native.sh "$appdir" "$version" "$stage"

# Type 2 runtime built from fedfad51acc2860b2916a1eef32ba4a500ff31ef.
# Build offline with APPIMAGE_RUNTIME pointing at the same release asset.
runtime=${APPIMAGE_RUNTIME:-"$stage/runtime"}
if [[ -z ${APPIMAGE_RUNTIME:-} ]]; then
  curl -fsSL --retry 3 -H 'Accept: application/octet-stream' \
    https://api.github.com/repos/AppImage/type2-runtime/releases/assets/657374641 -o "$runtime"
fi
echo "617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46  $runtime" | sha256sum -c -
mksquashfs "$appdir" "$stage/fs" -noappend -all-root -comp zstd -no-progress
cat "$runtime" "$stage/fs" > "$stage/image"
chmod 755 "$stage/image"
mv "$stage/image" "dist/tokensaver-desktop_${version}_x86_64.AppImage"
