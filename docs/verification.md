# TokenSaver v1.0.0 platform verification

## Desktop and CLI checks for v1.0.0

These results cover development builds leading up to v1.0.0.
On December 31, 2026, the Linux amd64 and macOS arm64 Go suites, desktop tests
and native webview walkthroughs passed. Both walkthroughs exercised the offline
tour, including dismissal and replay. The Linux run used an isolated Wayland
session and temporary agent settings. It also checked field and tab sizes,
the manual Claude Code guide and the next step after enabling Codex.
An isolated Linux StatusNotifier test used an alternate default port and
recorded the selected page. The tray opened a window, restored it and
navigated to Agents, Activity and Settings in the same process.

A temporary Namespace Mac running macOS 15.8.5, Go 1.27.5 and Xcode 16 built
the universal ZIP. The extracted app launched. Both its embedded CLI and a
separate arm64 CLI completed an MCP stdio read. The native smoke test used a
temporary project and verified the direct-only setup path. Intel execution,
Gatekeeper on a downloaded copy and live third-party chat sessions were not
part of this test.

**Unverified.** Native Windows execution, Linux arm64 execution, physical
desktop focus, hosted CI for this revision, attestations and live model quality.
See [client compatibility](compatibility.md) for individual discovery results
and [CI runs](https://github.com/nhrbuilds/tokensaver/actions) for hosted results.

## Verification on Linux amd64

The earlier 1.0.0 development checks on December 31, 2026 used Go 1.27.5 and temporary profiles.
The root Go suite, full race suite, vet, Staticcheck, both desktop build profiles, tagged
Desktop race tests, 32 filter checks, two timed fuzz runs and 480 Python
tests passed. The verbose replay matched its recorded report byte for byte.
The 20 exhaustive cases check every expected record. Nine use raw output.
Initial simultaneous cross-builds and race runs hit timeouts. The full
`go test -race -p 2 -timeout 25m ./...` run passed with all per-test checks
intact. The live provider study and the CI-only dependency check were
outside this verification.

The [connection exercise](compatibility.md#linux-connection-stability) ran
500 successful connections and project reads across two projects in ten
minutes. Active sessions, descriptor and goroutine counts returned to
baseline. The first exercise used a development build. The packaged CLI passed
another 500 connections in an accelerated repeat. These checks do not
measure every client or establish indefinite uptime.

The Linux webview passed both the standard smoke test and a separate run simulating the direct-only setup without tray support. This simulation does not exercise macOS itself.

The Linux webview smoke test ran on an isolated virtual Wayland display with
a private D-Bus session. A separate double-launch check confirmed that the
first process remained alive and the second exited with status 1. A temporary
instrumented build confirmed that the existing process completed its focus
handler. Whether a compositor grants focus is desktop-dependent.

## Reading the tables

- **Verified locally** — run on this workspace and observed.
- **Covered by tests** — a repository test exercises the behavior here or in CI.
- **Covered by CI** — defined in `.github/workflows/ci.yml` or `release.yml`;
  it needs a clean runner, a display or another operating system and was not
  re-run in this workspace.
- **Not verified** — no observed or automated evidence.

## Desktop

| Requirement | Status | Evidence and limitation |
| --- | --- | --- |
| Installation works on a clean supported system | Not verified | Packages were built and inspected locally. Clean OS installation remains unverified. |
| Single-executable launch works | Verified locally | Linux webview smoke passed in a private KWin session. Windows smoke is defined in CI. |
| Tray startup works | Covered by tests | `internal/tray/startup_test.go` (`TestListenRecognizesExistingTray`); the smoke script checks tray status and profile output. |
| Tray shutdown works | Covered by tests | `internal/tray/quit_test.go` (`TestQuitClosesOnlyCurrentDesktopWindows`); closing a window keeps the tray. |
| Connection badge updates correctly | Covered by tests | `internal/tray/badge_test.go` (`TestLiveBadge`). |
| Multiple clients can connect simultaneously | Verified locally | Four concurrent stdio clients and four HTTP clients in the headless exercise. |
| Multiple projects remain isolated | Verified locally | Each project returned its own marker at the same relative path in the connection exercise. |
| Agent configuration installation works | Covered by tests | `desktop/agents_install_test.go`, `internal/cli/init_agents_test.go`, `init_mcp_test.go`, `init_vibe_test.go`. |
| Existing user configuration is preserved | Covered by tests | `TestAgentProjectPreservesExistingSettings`, `TestAgentPreserveUserSettings`, `TestAgentUserStateIsReadOnly`; backups stay under `tokensaver/backups`. |
| Analytics match CLI results | Covered by tests | `desktop/overview_test.go` (`TestOverviewMatchesLocalAnalytics`). |
| Project selection works | Covered by tests | `TestProjectScope`, `TestAgentProjectConfinement`, and the desktop smoke test for switching folders, keeping Tools drafts and opening agent activity. |
| Reconnection works after restart | Covered by tests | `internal/cli/workspace_test.go` (`TestFixedBridgeRecovery`, `TestDetachTray`); a live agent restart was not observed here. |
| Error states are understandable | Not verified | UI wording needs a human interface review; the smoke script only asserts error elements stay hidden on success. |
| No background process leaks remain | Covered by tests | `TestQuitClosesOnlyCurrentDesktopWindows` and the smoke script ending within its timeout cover startup and shutdown; the bounded session exercise cannot rule out all long-term leaks. |

## CLI

| Requirement | Status | Evidence and limitation |
| --- | --- | --- |
| `tokensaver --help` | Verified locally | Exit 0; lists the commands. |
| `tokensaver version` | Verified locally | Prints `tokensaver 1.0.0`, matching `internal/version/version.go`. |
| `tokensaver doctor` | Verified locally | `doctor --no-cache` exits 0, reports 22 filters and completes an MCP stdio condense read; also covered by `internal/cli/doctor_test.go`. |
| `tokensaver serve` | Covered by tests | MCP stdio transport tests; `serve --help` verified locally. |
| `tokensaver config` | Covered by tests | Setup tests in `internal/cli/setup.go` tests; `config --help` verified locally. |
| `tokensaver init` | Covered by tests | `init_agents_test.go`, `init_mcp_test.go`, `init_vibe_test.go`, hook installer tests; `init --help` verified locally. |
| `tokensaver analytics` | Covered by tests | Analytics and effectiveness tests; `analytics --help` verified locally. |
| `tokensaver cache stats` | Verified locally | Exits 0 with entry count, byte count and directory; `cache stats --help` verified. |
| `tokensaver cache clear` | Verified locally | Exits 0 with entry count, byte count and directory; `cache clear --help` verified. |
| `tokensaver brief` | Covered by tests | `brief_test.go`; `brief --help` verified locally. |
| `tokensaver ask` | Covered by tests | `ask_test.go`, `ask_evidence_test.go`, `ask_scope_test.go`; `ask --help` verified locally. |
| Existing inspection and command workflows | Covered by tests | `go test ./...`, `tokensaver filters test` (32 passed) and the `measure.py` capture diff. |

`internal/cli/readiness_test.go` checks the checklist commands against the
built executable so the list cannot drift.

## Packaging

| Requirement | Status | Evidence and limitation |
| --- | --- | --- |
| Linux amd64 | Verified locally | Static stripped Linux CLI built from a clean source copy, 30,249,120 bytes. Version and stdio doctor passed. |
| Linux arm64 CLI | Verified locally | Cross-build only. Runtime unverified. |
| Windows amd64 | Verified locally | CLI and desktop ZIP cross-built on Linux. Native execution is covered by CI. |
| Windows arm64 CLI | Verified locally | CLI cross-build only. Runtime unverified. |
| macOS amd64 CLI | Verified locally | CLI cross-build only. Runtime unverified. |
| macOS arm64 CLI | Verified locally | Native build, version and MCP read passed in a macOS VM. |
| Linux AppImage | Verified locally | Built with the pinned, checksum-verified runtime. Extraction and the CLI doctor MCP read passed. |
| Linux Debian package | Verified locally | The unpacked executable reported 1.0.0. Inspected notices, icon and executable permissions. |
| Linux RPM package | Verified locally | Queried metadata and file list, including executable, launcher, notices and icon. |
| macOS desktop archive | Verified locally | Verified both architectures, notices and ad-hoc signature after ZIP extraction. Launched on Apple silicon. No notarization. |
| Windows installer | Not verified | Tested the per-user installer under Wine. The Windows CI job checks shortcuts, PATH, upgrade, downgrade rejection, uninstall and user data preservation. Verify its result and the interactive setup on Windows before release. |
| Windows desktop archive | Verified locally | ZIP integrity passed. The executable includes Windows icon resources and the archive includes licenses. |
| Artifact checksums | Verified locally | Before adding the macOS app, all 11 entries passed SHA-256 verification, including the six CLIs, four desktop packages and notices archive. |
| Version stamping | Verified locally | The tag check matched v1.0.0. A separate packaging probe converted 1.0.0-rc.1 to 1.0.0~rc.1 in DEB and RPM metadata, which both managers rank below 1.0.0. |
| Dependency notices | Verified locally | Checked the module names linked into Linux and Windows production builds against the core and desktop notices. Checked bundled font and icon credits. |
| Installation documentation | Verified locally | The script installed and upgraded a real binary from an isolated loopback server. Checksum failure and unmanaged files are covered by tests. |
| Uninstallation documentation | Verified locally | Script removal kept a sentinel file in the temporary home. OS package removal was not performed. |

## Limits of the measurements

- Gatekeeper behavior on a downloaded app remains unverified. The macOS app uses direct stdio. Linux and Windows arm64 downloads are CLI only.
- Live hook acceptance for Gemini, Copilot, Vibe and Cursor (see `docs/compatibility.md`).
- Clean-machine installation and native Windows GUI behavior remain unverified.
