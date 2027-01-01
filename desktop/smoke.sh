#!/usr/bin/env bash
# Run on a Linux or macOS desktop, or under xvfb-run on Linux. Only the test build embeds smoke.js.
set -euo pipefail
cd "$(dirname "$0")/.."
python3 desktop/prepare.py
tmp=$(mktemp -d)
tmp=$(cd "$tmp" && pwd -P)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/home" "$tmp/project" "$tmp/other"
printf 'module example\n\ngo 1.26.0\n' > "$tmp/project/go.mod"
printf 'module other\n\ngo 1.26.0\n' > "$tmp/other/go.mod"
tags=desktop,production,desktopsmoke
if [[ $(go env GOHOSTOS) == linux ]]; then tags+=,webkit2_41; fi
(cd desktop && go build -trimpath -tags "$tags" -o "$tmp/tokensaver" .)
export HOME="$tmp/home" XDG_CONFIG_HOME="$tmp/config" XDG_DATA_HOME="$tmp/data" XDG_CACHE_HOME="$tmp/cache"
export CODEX_HOME="$tmp/codex"
export SMOKE_PROJECT="$tmp/project" SMOKE_OTHER="$tmp/other" TOKENSAVER_ANALYTICS=on PATH="$tmp:$PATH"
python3 -c 'import subprocess, sys; subprocess.run([sys.argv[1]], timeout=60, check=True)' "$tmp/tokensaver" | tee "$tmp/log"
grep -qx 'Desktop smoke: PASS' "$tmp/log"
