# Changelog

## 1.0.0 (2026-12-31)

TokenSaver combines a local CLI, MCP server and an optional desktop app for
Linux, Windows and macOS. Start with `tokensaver doctor --no-cache --inspect`, then connect
one project over stdio or use the Linux or Windows tray for multiple workspaces.

**Release highlights**

- Added a Windows x64 per-user MSI and standalone portable desktop EXE alongside the ZIP.
- Added lifetime output savings to the Windows and Linux tray menus and the macOS menu bar.
- Simplified the chart tooltip and aligned both themes with the app icon.
- Replaced the second tray click with a native quit confirmation.
- Added interactive charts for Overview and Activity with per-agent filtering,
  keyboard navigation and a breakdown for each date.
- Added live MCP and proxy counts and recent agent names to the tray menu.
- Settings → Shared server lists each connected agent with its route,
  connections, start time and today's calls. Test connection and
  Diagnostics use a temporary sample project and need no folder.
- Only One project, the project profile and Tools ask for a folder.
  Overview, Activity and the tray always cover all folders.
- Matched Linux window and launcher IDs and added `install-launcher` for portable builds.
- Added Desktop tray shortcuts to reopen the window, connect agents, view
  activity and open settings.
- Added in-app configuration review and file export for all 19 agent entries.
  Added project setup for Cursor, Devin, Gemini CLI, Mistral Vibe and VS Code.
  Claude Code can register user settings through its installed CLI.
- Added a replayable offline Driver.js tour and a first-read guide for agents.
- Moved settings tabs into the title bar, put appearance controls in the sidebar
  and aligned desktop fields with their actions.
- Fixed macOS desktop compilation and kept agent setup on direct stdio.
- Fixed native Windows packaging, cache contention and path checks.
- Kept benchmark fixtures consistent across operating systems and corrected
  platform assumptions in the test suite.
- Added compact token totals and optional folder details to activity tooltips.
- The stdio server replies to malformed requests and gives pending calls
  time to finish when input closes. Oversized reads explain how to continue.
- Desktop reuses the open window. New project registrations reject overly
  broad folders, and existing stdio profiles receive a warning.
- The installer verifies checksums and refuses to replace unmanaged files.
  `sh scripts/install.sh uninstall` keeps local data.
- The [verification matrix](docs/verification.md) describes the checks
  and limitations. The [client matrix](docs/compatibility.md) distinguishes
  setup, connection and actual tool calls.

**Output evidence**

- Reduced diffs, git log bodies and `kubectl describe` sections state how many
  lines were left out, in place.
- `go test -v` shows skipped tests with their reasons, and a package `FAIL`
  line follows its results. `go build` and `go vet` keep package headers. Their
  views then save too little to be used on the suite's captures, so those are
  now returned raw: reduced cases went from 19 of 24 to 0 of 24 for each.
- `docker ps`, `compose ps` and `docker images` keep every column value.
- Compiler and linter views keep the source excerpts under errors. Folded
  warnings keep one excerpt when theirs are equal; differing excerpts are
  replaced by a count.
- RuboCop messages that follow an offense without a caret line are kept.
- Maven keeps compiler warnings, folding only exact repeats with a count, and
  states how many other warning lines it left out.
- The mypy check accepts a source excerpt only under its own finding.
- An indented line under a diagnostic, such as Go's `have`/`want`, stays with
  that diagnostic when others fold.
- Maven keeps the `BUILD FAILURE` / `BUILD SUCCESS` line.
- All 20 complete synthetic checks now preserve every record (was 14). Some
  views are larger as a result.

**Usage reports**
- Retry history is kept per MCP session and drops the least recently used
  session first. Clients of the stateless foreground HTTP server share one
  history, as do direct tray calls for one project without a session ID.
- CLI events carry telemetry version 2, so new CLI calls no longer make the
  outcome split unknown. Older events stay unknown.

**Desktop**
- Agents now opens with reusable workspace profiles and local icons for
  19 searchable entries across workspace, project and tray setup. Added
  Devin Local and CLI, Zed, Qwen Code and a separate Cline extension entry.
  Kiro and Qwen Code settings can be enabled after review.
- Kiro IDE and CLI now appear together when both are installed. The tray
  connects when clients discover tools without sending an initialization
  notification, so idle Kiro sessions appear in the count.
- Quitting from the tray closes all linked Desktop windows. Closing just
  a window leaves active connections running.
- Fixed bright, jagged edges on Linux tray icons and session badges by preserving transparent pixel colors.
- Overview shows local activity and net output estimates. The sidebar
  shows live tray status. Tools groups file search
  and prompt preparation. Settings groups Diagnostics, Shared server and Usage.
- Agents checks for supported clients and configuration entries. Review
  changes before enabling a profile. Existing files are backed up first.
- Desktop and CLI commands now use one executable. Choose AppImage, DEB
  or RPM on Linux, the portable Windows ZIP or the macOS app. The CLI continues
  to work without a desktop runtime.
- On Linux and Windows, Desktop starts or reuses the tray automatically. The tray shows live
  sessions and requires confirmation before disconnecting active clients.
- Added a Linux and Windows x64 application with project setup,
  read-only agent profiles, prompt preparation, file search, local usage
  reports, diagnostics and optional tray access.
- Added a Windows notification-area server with the same session badge,
  project registry and bridge as the Linux tray. The CLI remains standalone.

**Release review**
- Exact literal searches can include numbered surrounding lines. Adjacent
  matches share context without dropping hits.
- Source references share repeated location labels. Snapshots preserve JSON
  text without HTML escaping and check alternative edits around repeated lines.
- Added `refs` for scoped source mentions and `json` for exact JSON Pointer
  lookups. Both are available in the CLI and with MCP inspection enabled.
- The OpenCode comparison now checks workflow coverage, overall token usage
  and quality separately. Incomplete runs cannot pass.
- Added exact numbered line ranges in the CLI and MCP, per-file batch
  revisions and optional symbol index reuse.
- Added compact repeated blocks for compiler diagnostics, verbose Python
  tests, logs and diffs, with independent replay checks on 48 captures.
- Literal reads now stream across the 8 MiB file limit and fail explicitly
  when a line or the complete match set exceeds the budget. Compact mode
  also preserves exact literal results.
- MCP shell filters keep the original output when a transformation erases
  every line. Large unrecognized ESLint logs bypass unnecessary parsing.
- Recall reports original and redacted sizes separately.
- The OpenCode benchmark includes native grep, direct MCP and batch comparisons.
- New icon, tray artwork and outlined wordmarks. See [brand assets](docs/brand.md).

**Coverage**
- New analyzers: `git diff` and `git show` (repeated changes use exact
  ranges), `ls -R` and `tree` (bulk directories collapse), `docker
  ps`, `docker images`, `docker logs`, `docker compose ps/logs`, `kubectl
  logs` and `kubectl describe`, `npm audit`, `pip list`.
- New built-in filters: `next build` drops phase announcements, page counters
  and blank lines; `playwright test` drops passing-test lines and blank lines.
  Failures, warnings, test output, the route table and the summary stay.
- New agents: Gemini CLI (BeforeTool hook), GitHub Copilot (PreToolUse hook,
  experimental), opencode (plugin shim covering 2.x and 1.x >= 1.18.29).
  Cursor has a hook adapter; the installer points at the rules file until
  the hooks format is verified. `init --show` reports every agent's status.

**Safety**
- The hook leaves commands that clear or change `PATH` as written.
- Codex and Cursor get a rewrite, which carries `allow`, only for read-only
  commands. The Codex reply now puts `permissionDecision` inside
  `hookSpecificOutput`, as Codex documents it.
- That `allow` is withheld for reads outside the workspace or of secret files,
  and for `git` commands that would run a program named in configuration.
- Claude `Read(…)` deny and ask rules stop rewrites of commands that could
  read a matching path.

**Accuracy**
- Progress filters for cargo, pip, ninja/cmake, swift, rsync and terraform
  match only the tool's own status lines, so output that merely starts with
  words such as `Updating`, `Building` or `Compiling` stays.
- A `go test -v` package that exits early or fails in `TestMain` keeps the last
  lines of its passing tests, up to 100 lines.
- Log folding keeps a duration at least 5 times and 10 ms from the others.
- The tail of output over the capture limit keeps the end of a long line.
- `go test -v` and `cargo test` summaries keep panic, fatal, timeout and
  abort messages with their locations. The `go test -v` summary also counts
  skips and keeps error log lines from passing tests, and `cargo test
  --nocapture` keeps them too.
- `go test -C DIR -v` works.
- URL passwords that contain `@` or have an empty user are redacted, and the
  redaction scanner's memory stays bounded on very long lines.
- `grep` and `rg` output is regrouped only when each prefix is a file the
  command searched, so log timestamps are never read as paths. Log folding
  keeps duration outliers. `ls -l` and `docker ps -s` run as written.
- No built-in filter caps the number or width of lines, so `terraform plan`
  summaries, `systemctl status` errors and other late lines stay. `rsync` and
  `brew install`, `dotnet build` and `swift build` print "ok" only when the
  output is pure boilerplate, so dry runs, deletions, warnings and caveats
  stay. `make`, `ansible-playbook`, `ruff` and `tsc` no longer drop sub-make
  errors, debug messages or continuation lines. `df`, `du`, `jq` and similar
  commands now reduce little or nothing.
- A failed command can no longer read as success: TOML `on_empty` and
  `match_output` apply only on exit 0, a cut view of a failing command names
  its exit code, and a runtime guard prints the raw output whenever a
  reduction would hide every diagnostic.
- A user-chosen machine format (`eslint --format`, `jest --json`,
  `go test -json`, `terraform -json`, …) is honored, never replaced by a
  summary.
- `eslint` and `mypy` run as written instead of with a JSON flag, so a small
  run no longer prints more than the plain command. Repeated findings fold and
  list every position. The built-in `eslint` filter now drops only blank lines:
  it used to lose file names, crash text and findings past 60 lines. On the
  current capture in `benchmarks/RESULTS.md` the analyzer returns 14,879 of
  155,696 bytes (−90.4%).
- `go test` without `-v`, or with `-list` or `-bench`, runs exactly as
  written, and so does `go test -fuzz`, which streams. The `go test -v` summary keeps coverage figures and package-level
  panics, lists tests that never reported a result, and keeps pre-1.24 build
  errors.
- pytest keeps the ERRORS section and no longer overrides the project's
  traceback style. cargo keeps every distinct error location and the span
  labels. jest stack frames are no longer dropped for being `<anonymous>`,
  ESM or under `dist/`.

**Reliability and safety**
- The rewriter no longer wraps commands with redirects, substitutions,
  background jobs or a `TOKENSAVER_DISABLED=1` prefix; Claude's
  permissions.deny and ask rules are honored, and mutating git commands run
  as typed for agents whose rules cannot be read.
- A failed recall store falls back to the raw output instead of printing a
  cut view with no way back.
- Streaming commands (`tail -f`, `watch`, `docker compose up`, dev servers)
  pass through instead of buffering forever; a grandchild that holds the pipe
  open no longer blocks a run after the command finished, even when it keeps
  writing. Everything the command itself wrote is still delivered.
- The recall directory is tightened to 0700 and credential-shaped arguments
  are redacted before the stored command line is written.
- MCP registration no longer enables shell execution by default; it is
  opt-in (`--shell` or an interactive yes).
- Release builds are provenance-attested, version-stamped from the tag, and
  CI gains govulncheck and a fuzz smoke run.

**Review fixes**
- The Copilot hook no longer sends a permission decision, and Gemini's
  no-op reply is an empty document: no hook can approve a command.
- doctor, `init --show` and uninstall recognize every agent's entries,
  including after the binary moved.
- OpenCode's rewrite shares the hook guards: exclusions, kill switch,
  PATH-aware prefix, no-mutating rule.
- The guard covers Python exceptions, npm ERR!, Kubernetes reasons and
  signals.
- `docker logs`, `compose logs` and `kubectl logs` no longer omit lines. Only
  consecutive lines that repeat, apart from timestamps, durations and IDs,
  fold into the first one and a count, so a unique failure such as
  `status=503` stays. The README fixtures shrink to 337 B and 342 B because
  they are mostly one health check. A log without repeats passes through
  whole.
- Time spent blocked on a slow stdout no longer counts against the
  grace after the child exits, so the tail of the output is not dropped; the
  escalation timer disarms when the child is reaped; Claude deny rules with colons match exactly; `init --mcp --yes`
  no longer prompts.
- cargo names every error location, git diff keeps lines byte-for-byte,
  docker ps keeps every published port mapping, docker images keeps
  tags, explicitly listed bulk directories are never collapsed, `-f` is
  only "follow" where it means follow, and `docker compose ps` parses.
- Recall redacts recognized credential shapes (secret-named keys,
  Authorization and x-api-key headers, private key blocks, URL passwords,
  known token formats) from the stored body. The matching is heuristic and can
  miss a secret. It does not cover the output printed to the agent.
- A result in which redaction would change something is no longer written to
  the MCP result cache; the caller gets it unchanged.
- Report-file analyzers such as vitest keep the report and the console output
  in the recall entry, and never print the console output instead of the
  summary. Without a recall entry they list every finding.

**MCP server behavior changes**

- Unambiguous input variants can run as their canonical calls. The tool
  schema explains when context means lines or characters. The [offline
  checks](benchmarks/METHOD.md#offline-mcp-checks-for-v100) cover 64 examples.
  Live failure rates after these changes remain unmeasured.
- A command that exits non-zero now sets `IsError` on the filtered and
  analyzer paths too.
- A successful command whose output exceeds the output budget or the 8 MiB
  lossless ceiling is no longer reported as an error. It returns the start of
  the output and a recall hint.
- A result that would be cut and cannot be stored for recall (disabled or
  failing store) is returned whole, ignoring `max_chars` and `max_lines`.
- Past the 10 MiB capture limit the result holds the start and the end of the
  output, says that the middle was omitted and states how the command ended. No
  recall entry is stored.
- A background process that still holds the output after the command exits is
  read until it is silent for 1 s, for at most about 5 s, by `run` and the
  shell tools alike. The result says when reading stopped before the pipe
  closed.
- A call that times out returns the output captured so far.
- When an analyzer cannot read the output, the built-in filter applies as it
  does in `run`.

**Startup**
- Regular expressions compile on first use instead of at startup. The
  Tree-sitter grammar and JSON schema packages still initialize on every run.

**Known limits**
- `run` buffers up to 10 MiB until the command ends. SIGKILL, including
  `timeout -s KILL`, loses the buffered output.
- Credential redaction is heuristic.
- MCP cache records written before this version may hold credentials until you
  run `tokensaver cache clear`.
- Windows job assignment failures are surfaced instead of silent.
