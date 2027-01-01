#!/bin/sh
# Install a tokensaver release binary into ~/.local/bin. POSIX sh, no sudo.
# Verifies the SHA-256 checksum published with the release. The GitHub
# repository defaults to nhrbuilds/tokensaver and can be overridden:
#   TOKENSAVER_REPO=owner/repo sh scripts/install.sh [version]
set -eu

repo="${TOKENSAVER_REPO:-nhrbuilds/tokensaver}"
release_base="${TOKENSAVER_RELEASE_BASE_URL:-https://github.com/$repo/releases/download}"
version="${1:-latest}"
prefix="${TOKENSAVER_PREFIX:-$HOME/.local}"

binary="$prefix/bin/tokensaver"
receipt="$prefix/bin/.tokensaver-installed.sha256"

checksum() {
    if command -v sha256sum >/dev/null 2>&1; then
        digest=$(sha256sum < "$1") || return 1
    else
        digest=$(shasum -a 256 < "$1") || return 1
    fi
    printf '%s\n' "${digest%% *}"
}

# A previous script installation has a matching receipt. Never run an
# unknown executable to decide whether it is ours to replace or remove.
if [ -e "$binary" ] || [ -L "$binary" ] || [ -e "$receipt" ] || [ -L "$receipt" ]; then
    if [ -L "$binary" ] || [ ! -f "$binary" ] || [ -L "$receipt" ] || [ ! -f "$receipt" ]; then
        echo "install.sh: unmanaged installation at $binary. Move it aside or choose another TOKENSAVER_PREFIX." >&2
        exit 1
    fi
    recorded=$(cat "$receipt")
    installed=$(checksum "$binary")
    if [ "$recorded" != "$installed" ]; then
        echo "install.sh: $binary changed since installation. Move it aside and keep its receipt." >&2
        exit 1
    fi
fi

if [ "$version" = uninstall ]; then
    if [ -f "$binary" ]; then
        rm "$binary" "$receipt"
        echo "Removed $binary. User data was kept."
    else
        echo "No installed TokenSaver binary at $binary"
    fi
    exit 0
fi

os=$(uname -s)
arch=$(uname -m)
case "$os" in
    Linux) os_name=linux ;;
    Darwin) os_name=darwin ;;
    *) echo "install.sh: unsupported operating system: $os" >&2; exit 1 ;;
esac
case "$arch" in
    x86_64|amd64) arch_name=amd64 ;;
    aarch64|arm64) arch_name=arm64 ;;
    *) echo "install.sh: unsupported architecture: $arch" >&2; exit 1 ;;
esac

if [ "$version" = latest ]; then
    # Resolve the latest release tag through the redirect of the releases page.
    latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' \
        "https://github.com/$repo/releases/latest")
    case "$latest" in
        */releases/tag/*) version="${latest##*/}" ;;
        *) echo "install.sh: no published release found for $repo" >&2; exit 1 ;;
    esac
fi
version="${version#v}"
case "$version" in
    ''|*[!0-9A-Za-z.+-]*) echo "install.sh: invalid release version" >&2; exit 1 ;;
esac

asset="tokensaver_${version}_${os_name}_${arch_name}"
url="${release_base}/v${version}/${asset}"

# Stage on the destination filesystem so the binary replacement is atomic.
mkdir -p "$prefix/bin"
tmp=$(mktemp -d "$prefix/bin/.tokensaver-install.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
echo "Downloading $url"
curl -fsSL -o "$tmp/tokensaver" "$url"
curl -fsSL -o "$tmp/tokensaver.sha256" "$url.sha256"

expected=$(cut -d' ' -f1 "$tmp/tokensaver.sha256")
actual=$(checksum "$tmp/tokensaver")
if [ "${#actual}" -ne 64 ] || [ "$expected" != "$actual" ]; then
    echo "install.sh: checksum mismatch for $asset" >&2
    exit 1
fi
chmod 0755 "$tmp/tokensaver"
printf '%s\n' "$actual" > "$tmp/receipt"
mv -f "$tmp/tokensaver" "$binary"
mv -f "$tmp/receipt" "$receipt"
echo "Installed TokenSaver $version into $binary"

case ":$PATH:" in
    *":$prefix/bin:"*) ;;
    *)
        echo "NOTE: $prefix/bin is not on your PATH. Add this to your shell profile:" >&2
        echo "  export PATH=\"$prefix/bin:\$PATH\"" >&2
        ;;
esac

echo "Next: tokensaver doctor --no-cache --inspect"
