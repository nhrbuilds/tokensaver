# Development

## Build and check

Use Go 1.27.5 or newer. CI and release builds read the toolchain version from the root `go.mod`. Keep the desktop toolchain in sync when updating it.

The first build downloads the [Go MCP SDK](https://github.com/modelcontextprotocol/go-sdk), the [pure-Go Tree-sitter runtime and grammars](https://github.com/odvcencio/gotreesitter), the [mvdan/sh](https://github.com/mvdan/sh) command parser, [go-toml v2](https://github.com/pelletier/go-toml) and [Go YAML v3](https://go.yaml.in/yaml/v3). See the [parser notices](../THIRD_PARTY_NOTICES.md). The binary needs no language SDK or external parser at runtime.

```sh
go build -o ./build/ ./cmd/tokensaver
./build/tokensaver version
./build/tokensaver doctor --allow-shell
```

On Linux or macOS, `make` builds a smaller CLI with cgo disabled and debug symbols stripped. The trailing slash in
`-o ./build/` tells Go to create a directory and pick the executable name
for your platform. The standalone CLI has one entry point, `./cmd/tokensaver`.
Use `go run ./cmd/tokensaver version` to try it without leaving a binary.

For a static Linux binary or cross-build without Make, disable cgo.

```sh
CGO_ENABLED=0 go build -trimpath -o ./build/ ./cmd/tokensaver
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o ./build/darwin-arm64/ ./cmd/tokensaver
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o ./build/windows-amd64/ ./cmd/tokensaver
go test ./...
go test -race ./...  # requires a supported host with cgo
go vet ./...
```

The doctor command checks the root and storage, then performs discovery
and a read over stdio. Use `--tray` or `--http` for a required authenticated
probe of an existing project registration. No shell tool is invoked.
`tokensaver serve` waits for MCP messages on stdin. Only protocol traffic goes to stdout.

## Desktop

The Desktop app is a separate Go module. Standard `go build`, `go test ./...`
and the CLI installer do not build or install Wails. The desktop module imports
the existing CLI and routes command arguments to it before initializing Wails.
The window runs the same executable for CLI operations. Only the standalone
CLI starts HTTP without arguments. Both support explicit `start`.

Desktop package and smoke scripts use Python 3 to prepare Driver.js and Chart.js. Before
running Go commands directly in the desktop module, run `python3 desktop/prepare.py`
from the repository root (`python desktop/prepare.py` on Windows). It fetches
the pinned npm distributions once, verifies each browser asset by SHA-256
and reuses them offline. No Node.js or runtime download is required.

**Linux x86-64** needs GTK 3 and WebKitGTK 4.1. On Ubuntu 24.04, the runtime
packages are `libgtk-3-0t64` and `libwebkit2gtk-4.1-0`. For development, install
`build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev python3`.
The optional tray needs a StatusNotifier host. For a local desktop binary,
run `./build/tokensaver-desktop install-launcher` once. This registers a
user-level `tokensaver.desktop` file and a 128 px icon so the Wayland app
ID resolves even outside a package. DEB and RPM already install both files.
To undo a portable install, remove the launcher from the applications folder
and its `icons/hicolor/128x128/apps/tokensaver.png` from your user data
directory (normally `~/.local/share`).

**Windows x64** uses the Microsoft Edge WebView2 Runtime. In Git Bash on
Windows, run `bash desktop/build.sh windows` with Go, Python 3 and MinGW
(`windres`) on PATH. This produces a portable ZIP containing `tokensaver.exe`
and notices. Linux can cross-build the package using ImageMagick and LLVM for the icon.

**Windows installer and standalone EXE** use the tested ZIP as input.
On Debian 13, install `python3`, `wixl` and `msitools`. From the repository
root, with one Windows desktop ZIP in `dist/`, run

```sh
python3 desktop/packaging/windows/installer.py dist/*_windows_amd64.zip
```

The versioned MSI and portable EXE are written beside the ZIP. The installer
uses Windows Installer tables with no downloaded runtime or custom executable
actions. Keep the upgrade and component GUIDs stable across releases. MSI
compares three numeric version fields, so preview suffixes are ignored.
A same-number preview and final build replace each other. Use distinct
numeric versions when you need downgrade protection.

To install silently on Windows, use `msiexec /i "path-to-package.msi" /qn`.
Append `DESKTOPSHORTCUT=1` or `STARTTRAY=1` to opt in. Installation targets
`%LOCALAPPDATA%\Programs\TokenSaver` for the current user. The WebView2
Evergreen Runtime must already be installed. No Store credentials are used.
Release binaries and packages are unsigned.

**macOS** needs a Mac with Xcode command line tools and Go. Run
`bash desktop/build.sh darwin` to compile both Intel and Apple silicon
executables, combine them into one app, sign it ad hoc and create a ZIP
under `dist/`. The deployment target is macOS 13. This experimental app
supports direct project connections and shows lifetime savings in the menu bar.
It has no shared tray server, Developer ID signature
or notarization. Test a local build before distributing it.

From a Linux amd64 checkout with Go 1.27.5 or newer, run these commands to create
an AppImage, DEB, RPM and Windows ZIP in `dist/`. Linux packaging uses Bash,
curl, dpkg-dev, rpm, squashfs-tools, librsvg2-bin and desktop-file-utils.
The AppImage build verifies the official x86-64 runtime against a pinned
SHA-256. Set `APPIMAGE_RUNTIME` to the same local runtime to build offline.
Windows ZIP packaging also uses Python 3. The
frontend and fonts are embedded, with no Node.js or Wails CLI build step.

```sh
bash desktop/build.sh linux
bash desktop/build.sh windows
(cd desktop && go test -race -tags desktop,production,webkit2_41 ./...)
bash desktop/smoke.sh
```

Run the last command from a graphical session or use `xvfb-run -a bash desktop/smoke.sh`.
A nested test compositor needs its own `XDG_RUNTIME_DIR` and D-Bus session.
Otherwise its accessibility bus replaces the socket of your desktop session.
It builds a test-only driver into the actual window, creates an isolated home and
project, invokes the built-in CLI and verifies both themes, agent profiles,
a numbered read, a prompt, real Overview and Activity records, project switching,
agent setup and cancellation, usage reporting, the Shared server page at two
window sizes in both themes, and a stdio MCP check. The driver is excluded from distributed builds.

On Windows, run `pwsh -NoProfile -File desktop/smoke.ps1` for the same checks.
On macOS, run `bash desktop/smoke.sh` to verify the direct project profile,
settings and MCP read without a tray. The shell smoke tests use Python 3.
Before releasing, exercise a native file picker and clipboard on each platform.
On Linux and Windows, confirm the tray starts automatically, run **Test connection** in **Settings → Shared server**, close the
window, check the tray session count with a connected agent, then quit from
the tray. A direct profile continues to work without a running tray.

## Repository layout

| Path | Purpose |
| --- | --- |
| `cmd/tokensaver/` | Standalone CLI entry point and end-to-end tests |
| `scripts/` | [Release installer](../scripts/install.sh) and local stability check |
| `Formula/` | [Homebrew recipe](../Formula/tokensaver.rb) for building the CLI from source |
| `build/` | Local CLI binaries and cross-builds, ignored by Git |
| `dist/` | Release binaries and desktop packages, ignored by Git |
| `internal/cli/` | Command dispatch, agent profiles, proxy lifecycle, launcher and workspace bridge |
| `internal/proxy/` | Loopback provider proxy, route allowlists, private state and metrics |
| `internal/dialect/` | Raw-span JSON editing and provider request transformations |
| `internal/route/` | Explicit worker tasks, credentials and per-session route targets |
| `internal/server/` | MCP server, tools, HTTP endpoint and tray session routing |
| `internal/registry/` | Project registration data: roots, addresses and tokens |
| `internal/tray/` | Linux and Windows tray UI and session badge |
| `desktop/` | Wails window, native dialogs, bundled interface and CLI adapter |
| `internal/version/` | Shared release version |
| `internal/condense/` | Streaming output limits, diagnostics and test progress |
| `internal/inspect/` | Symbol lookup, language parsers and snapshots |
| `internal/analytics/` | Local usage records, calendar periods and reports |
| `internal/cache/` | Private file cache and maintenance |
| `internal/filters/`, `internal/run/`, `internal/recall/`, `internal/rewrite/`, `internal/hooks/`, `internal/proc/` | TOML filters, proxy runner, recall store, shell rewriting, hook payloads and process groups |
| `assets/` | [Icon, wordmarks and brand colors](brand.md) |
| `examples/` | Agent instructions |
| `benchmarks/` | Measurements and optional model trials |

Tests live beside the code they exercise. Provider proxy and routing tests use
fake upstreams and do not make paid model calls. The Python benchmark runner
sends prompts only when invoked with `--run` and an explicit `--model`. See [benchmark
notes](../benchmarks/RESULTS.md).

## Release checks

See [platform verification](verification.md) for the environments tested and known limits.

Use a clean checkout and confirm the target repository before tagging.
The installer and Homebrew formula default to `nhrbuilds/tokensaver`. The installer
also accepts `TOKENSAVER_REPO=owner/repo`. For other hosts or a checkout
without published releases, build from source.

- Check that the tag matches `internal/version/version.go`. Wait for native
  Linux, macOS and Windows CI to pass on that commit. Cross-compilation alone
  does not exercise OS-specific process handling.
- Run `go vet ./...`, the CI Staticcheck command, the race suite and
  `tokensaver filters test`. Run both fuzz targets from the CI workflow.
- Check the [current measurements](../benchmarks/RESULTS.md). Run
  `go test ./internal/condense -run '^$' -bench BenchmarkLiteralRead -benchmem`
  for the in-memory sparse literal lookup. Its input is 128 repetitions of
  one 32 KiB chunk followed by one matching line. It excludes disk, cache,
  client and JSON costs.
- Match the source version and first changelog heading to the intended tag,
  omitting the tag's leading `v`. For a candidate such as `1.0.0-rc.1`, use
  that exact version in both places. The workflow marks the release as a
  prerelease. Linux package metadata uses `1.0.0~rc.1` so the stable build
  sorts later. Filenames keep the original tag version.
- [CI](../.github/workflows/ci.yml) runs on pull requests, pushes to `main`
  and manual dispatch. Each native runner uploads its CLI and desktop
  artifacts for seven days. Linux packages the AppImage, DEB and RPM,
  Windows tests and packages the portable EXE and macOS packages the universal app.
  A Debian job builds the MSI from the Windows ZIP. A fresh Windows runner
  tests setup, upgrades, downgrade rejection and uninstall before uploading
  `desktop-Windows-Installer`. Only the release builds go into GitHub Releases.
  The previous-version fixture uses the same payload and tests installer
  behavior, not application data migration from an earlier binary.
  The notice check compares linked module names and versions against the
  inventories. Review license terms and asset permissions separately.
- A `v*` tag runs the same CI checks. The [release workflow](../.github/workflows/release.yml)
  downloads the tested desktop packages from that run and builds six CLI
  binaries. It checks the tag and expected files before generating checksums,
  attestations and a GitHub release.
  Verify the published checksum files and test a download in a temporary prefix.
  The Homebrew formula is HEAD-only during development. Add a stable URL
  and verified SHA-256 from the actual release archive before offering
  versioned Homebrew installs.

## Icon exports

The SVG is the source. After changing it, use librsvg to regenerate both PNGs from the repository root. The tray image is embedded at build time.

```sh
rsvg-convert assets/icon.svg -o assets/icon.png
rsvg-convert -w 48 assets/icon.svg -o internal/tray/tray.png
```

## Distribution

Release builds provide a `tokensaver_VERSION_notices.tar.gz` alongside the
CLI executables. Include it when redistributing the CLI. Desktop packages
include notices inside the package. Recheck the dependency versions and
licenses after module updates. See [the contribution policy](../CONTRIBUTING.md#original-work).

## Recheck the figures

From the repository root, with Go and the Python packages in
[requirements.txt](../benchmarks/requirements.txt) installed, run the following.
The first command scores the saved sessions. The others replay tool output
against the local code. The first run may download tokenizer data.
None sends a prompt to an agent.

```sh
python3 -B benchmarks/workflow_coverage.py
python3 -B benchmarks/holdout_suite.py
python3 -B benchmarks/holdout_unseen.py
python3 -B benchmarks/measure.py
```

For the two JSON reports, compare the `totals.o200k_base` fields. The
reduction uses total tokens before and after across all cases. Count rows
where the second `o200k_base` number is smaller than the first to see how
often an individual output shrank. The two measures can differ substantially.

Historical comparisons that reference earlier development commits cannot be replayed from the public source tree alone. The commands above use published fixtures and recorded totals.
