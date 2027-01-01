#!/usr/bin/env bash
# Use the native host for each package. Linux can also cross-build Windows.
set -euo pipefail
cd "$(dirname "$0")/.."

target=${1:-$(go env GOHOSTOS)}
version=$(sed -n 's/^var Version = "\(.*\)"/\1/p' internal/version/version.go)
archive="dist/tokensaver-desktop_${version}_${target}_amd64.zip"
tags=desktop,production
flags="-s -w"
ext=
case "$target" in
    linux)
        tags+=,webkit2_41
        export CGO_ENABLED=1
        ;;
    windows)
        ext=.exe
        export CGO_ENABLED=0
        ;;
    darwin)
        if [[ $(go env GOHOSTOS) != darwin ]]; then
            echo "The universal app requires a Mac with Xcode command line tools." >&2
            exit 1
        fi
        ;;
    *)
        echo "Usage: desktop/build.sh [linux|windows|darwin]" >&2
        exit 2
        ;;
esac

if [[ $(go env GOHOSTOS) == windows ]]; then
    python desktop/prepare.py
else
    python3 desktop/prepare.py
fi
mkdir -p dist
stage=$(mktemp -d "$PWD/dist/desktop.XXXXXXXX")
resource=
cleanup() {
    if [[ -n "$resource" ]]; then rm -f "$resource"; fi
    rm -rf "$stage"
}
trap cleanup EXIT

if [[ $target == darwin ]]; then
    bash desktop/packaging/macos.sh "$stage" "$version" "$tags" "$flags"
    exit
fi

# Go links .syso files in the main package. Build resources in the staging
# directory so native LLVM tools never have to parse a Git Bash path.
if [[ $target == windows ]]; then
    image_tool=magick
    if [[ $(go env GOHOSTOS) == linux ]] && ! command -v magick >/dev/null; then
        image_tool=convert
    fi
    if [[ $(go env GOHOSTOS) == windows ]]; then
        resource=$(mktemp "$PWD/desktop/icon-XXXXXXXX_windows_amd64.syso")
        (
            cd "$stage"
            # ICO entries can hold PNGs directly. Reuse the embedded 128px icon.
            python - <<'PYICON'
from pathlib import Path
import struct

png = Path("../../desktop/ui/icon.png").read_bytes()
width, height = struct.unpack_from(">II", png, 16)
header = struct.pack("<HHH", 0, 1, 1)
entry = struct.pack("<BBBBHHII", width, height, 0, 0, 1, 32, len(png), 22)
Path("icon.ico").write_bytes(header + entry + png)
PYICON
            echo '1 ICON "icon.ico"' > icon.rc
            windres -F pe-x86-64 -O coff -i icon.rc -o icon.obj
            cp icon.obj "$resource"
        )
    elif command -v "$image_tool" >/dev/null && command -v llvm-rc >/dev/null && command -v llvm-cvtres >/dev/null; then
        resource=$(mktemp "$PWD/desktop/icon-XXXXXXXX_windows_amd64.syso")
        (
            cd "$stage"
            "$image_tool" ../../assets/icon.png -define icon:auto-resize=256,64,48,32,16 icon.ico
            echo '1 ICON "icon.ico"' > icon.rc
            MSYS2_ARG_CONV_EXCL='*' llvm-rc /no-preprocess /FO icon.res icon.rc
            MSYS2_ARG_CONV_EXCL='*' llvm-cvtres /machine:x64 /timestamp:0 /out:icon.obj icon.res
            cp icon.obj "$resource"
        )
    else
        echo "Windows packaging requires ImageMagick and LLVM for the app icon" >&2
        exit 1
    fi
fi

export GOOS="$target" GOARCH=amd64
(
    cd desktop
    go build -trimpath -tags "$tags" -ldflags "$flags" -o "$stage/tokensaver$ext" .
)
if [[ $target == linux ]]; then
    bash desktop/packaging/linux.sh "$stage" "$version"
    exit
fi
cp -R licenses "$stage/"
cp LICENSE THIRD_PARTY_NOTICES.md desktop/NOTICE.md desktop/THIRD_PARTY.txt \
    assets/icon.png desktop/packaging/README.txt "$stage/"
(
    cd "$stage"
    python_cmd=python3
    if [[ $(go env GOHOSTOS) == windows ]]; then python_cmd=python; fi
    "$python_cmd" -m zipfile -c package.zip "tokensaver$ext" \
        LICENSE THIRD_PARTY_NOTICES.md NOTICE.md THIRD_PARTY.txt licenses icon.png README.txt
)
mv "$stage/package.zip" "$archive"
echo "$archive"
