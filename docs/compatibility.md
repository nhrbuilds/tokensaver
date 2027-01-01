# Client compatibility

## Model-free MCP checks

On Linux, **Claude Code and Qwen Code reached L4** in the release check.
Each client ran with a temporary home, settings and project. The checks used
local stdio with no model prompts or account sign-in. The level describes the
specific command and profile tested. A successful list command can show only
a saved entry, so L4 requires a positive connection result.

| Level | Evidence required |
| --- | --- |
| L1 | Generated configuration |
| L2 | Parsed configuration syntax |
| L3 | Client accepted or listed the configuration |
| L4 | Client discovered and connected to the MCP server |
| L5 | A tool call through that client succeeded |
| L6 | Reconnection through that client succeeded |
| L7 | That client worked across multiple projects |

| Linux client | Level | Command and observation |
| --- | --- | --- |
| Claude Code 2.1.341 | L4 | The generated `.mcp.json` showed Pending approval. After `claude mcp add --scope local tokensaver -- /absolute/path/tokensaver serve` in the temporary Git project, `claude mcp list` reported Connected. |
| Qwen Code 0.0.14 | L4 | `qwen mcp add tokensaver /absolute/path/tokensaver serve` then `qwen mcp list` reported Connected. |
| Codex CLI 0.169.0 | L3 | `codex mcp list` and `codex mcp get tokensaver` showed the enabled stdio entry from `init --agent codex --mcp`. |
| Gemini CLI 0.40.0 | L3 | `gemini mcp list --debug` showed the temporary user entry as Disconnected. The project entry alone was absent from the list. |
| Devin CLI 3000.17.27 | L3 | `devin mcp list --process-model in-process` listed the temporary Git project's local registration. |
| Cursor 3.36.4 and VS Code 1.117.0 | L3 | Each editor's `--add-mcp` with separate `--user-data-dir` and `--extensions-dir` accepted TokenSaver. The resulting JSON contained its command. |
| OpenCode 2.4.6 | L3 | `opencode debug config --standalone` showed the generated project server, arguments and root. The client also accepted a temporary user entry. `opencode mcp list --standalone` returned an empty list in both cases. A connected session was not verified in this run. |
| Kiro CLI 3.14.0 | L2 | Parsed `.kiro/settings/mcp.json` from `init --agent kiro --mcp`. Both `kiro-cli mcp list workspace` and `kiro-cli mcp status --name tokensaver` required login. |
| GitHub Copilot CLI 0.0.351 | L2 | Parsed the local stdio JSON. `copilot help commands` exposed only the interactive `/mcp show` for listing. |
| Zed 1.6.3 | L2 | Parsed the `context_servers` settings. `zed --help` exposed no headless MCP list command. |
| Antigravity and ZCode | L2 | Parsed stdio JSON. Both desktop launchers failed during sandbox startup on `--help`. |

L2 JSON checks used `python3 -m json.tool` on the temporary files. For setup
instructions, see [Agent configuration](agents.md). The levels above cover
discovery during this run. Earlier benchmark sessions, hooks and installer
tests have separate evidence below.

## Linux connection stability

Reproduce with `go run scripts/stability.go /absolute/path/tokensaver` from
the repository root. This requires Linux procfs and permission to listen on
loopback. The harness creates a temporary home and two projects with different
markers at the same relative path. Each connection reads its project's marker
once through MCP, then closes. The 62 full groups each hold four stdio processes
and four HTTP sessions open together. A final group of two per transport
brings the total to 500.

The Go harness hosts the tray's HTTP server and session handler on an ephemeral
loopback port. Process samples include the SDK clients and headless server.
The separate stdio children and native tray menu fall outside those samples.
Connect time includes MCP initialization and, for stdio, process launch.
First-call time starts after connection. The read workload uses no cache.

The 10 min 1 s run completed all 500 connections, marker reads and disconnects.
The end sample, taken after one idle second, met the local limits of zero
sessions, at most four extra goroutines and four extra descriptors, and at
most 16 MiB of additional resident memory.

| Sample | HTTP sessions | RSS (KiB) | Goroutines | Open descriptors | Analytics (bytes) | Cache (bytes) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Before | 0 | 14,516 | 2 | 8 | 0 | 0 |
| Group 1 | 4 | 21,436 | 34 | 25 | 752 | 0 |
| Group 41 | 4 | 13,852 | 34 | 26 | 30,890 | 0 |
| Group 61 | 4 | 12,608 | 32 | 24 | 45,953 | 0 |
| After | 0 | 13,616 | 2 | 8 | 47,084 | 0 |

| Transport | Connections | Connect median / p95 (ms) | First call median / p95 (ms) |
| --- | ---: | ---: | ---: |
| stdio | 250 | 54.28 / 135.03 | 5.08 / 23.22 |
| HTTP | 250 | 64.19 / 152.13 | 1.81 / 18.64 |

A second run used the packaged Linux amd64 CLI and strict, whole-result
marker comparisons. All 500 connections passed in 31 seconds with the optional
`30s` argument. Sessions returned to zero, goroutines to two and descriptors
to eight. RSS rose from 18,792 to 26,944 KiB. This shorter run used different
machine load and is a functional check, separate from the timings above.

## Evidence labels

| Status | Meaning |
| --- | --- |
| Verified | The actual client successfully used TokenSaver in a recorded session |
| Configuration verified | The installer's merge, backup and uninstall are covered by repository tests |
| Protocol verified | The MCP protocol behaviour passed in-memory transport tests |
| Generated only | Only configuration or profile generation was checked |
| Untested | No verified integration test |

## Hook, MCP and rules surface

| Client | Hook | MCP registration | Rules block | Status | Evidence |
| --- | --- | --- | --- | --- | --- |
| Claude Code | `PreToolUse` (Bash), no permission decision | `init --mcp` (project or user) | `rules --agent claude` | Configuration verified; live CLI sessions recorded in benchmarks (reader, not the hook) | `internal/cli/hook_init_test.go`, `hook_safety_test.go`, `init_mcp_test.go`, `internal/hooks/hooks_test.go` |
| Codex CLI / Desktop | `PreToolUse` in `CODEX_HOME/hooks.json`, rewriting read-only commands with `allow` | `init --mcp` (user scope) | `rules --agent codex` | Configuration verified; live Codex sessions recorded in benchmarks (exec/reader); hook acceptance is a known client limitation | `internal/cli/hook_init_test.go`, `init_mcp_test.go`, `internal/hooks/hooks_test.go` |
| Gemini CLI | `BeforeTool` in `~/.gemini/settings.json`, no decision | configured through the client's own MCP settings | `rules --agent gemini` | Configuration verified; live untested | `internal/cli/init_agents_test.go`, `internal/hooks/hooks_test.go` |
| GitHub Copilot CLI | `PreToolUse` in its own hooks file, no decision | configured through the client's own MCP settings | `rules --agent copilot` | Configuration verified; the rewrite field is verified by documentation only | `internal/cli/init_agents_test.go`, `internal/hooks/hooks_test.go`, `init --show` note |
| Cursor | adapter exists; installer prints rules guidance because the hook format is unverified | configured through the client's own MCP settings | `rules --agent cursor` | Generated only; live untested | `internal/cli/init.go` (`cursor`), `rules.go` |
| OpenCode | plugin shim calling `tokensaver rewrite` | `init --mcp` (project) | `rules --agent opencode` | Configuration verified; live MCP sessions recorded in benchmarks; the plugin shim itself is verified by installer tests only | `internal/cli/init_agents_test.go`, `init_mcp_test.go`, benchmark studies |
| Kiro CLI / IDE | none (MCP only) | `init --mcp --agent kiro` (project `.kiro/settings/mcp.json`) | `rules --agent kiro` | Configuration verified; live sessions recorded in benchmarks (MCP) | `internal/cli/kiro_test.go`, `init_mcp_test.go` |
| Mistral Vibe | `pre_tool` in `hooks.toml`, no decision | via `vibe mcp add` | `rules --agent vibe` | Configuration verified; live untested | `internal/cli/init_vibe_test.go` |

## Profile generation and launcher

All 19 Desktop entries have a matching `tokensaver config AGENT --stdio`
command. The [agent setup table](../README.md#agent-setup-table) lists the
commands and destinations. Exporting a valid profile does not establish
whether a given client version will load it or choose the tool.

| Client | Surface | Status | Evidence |
| --- | --- | --- | --- |
| Claude Code | `config claude`, `config claude --auto`, `launch claude` | Generated only; launcher lives in `internal/cli/launch_test.go` | `internal/cli/setup.go` tests |
| Claude Desktop | `config claude-desktop`, desktop app entry (manual merge) | Generated only | `internal/cli/setup.go`, `desktop/agents_test.go` |
| Codex | `config codex` (TOML and JSON), `launch codex` | Generated only | `internal/cli/setup.go`, `launch_test.go` |
| OpenCode | `config opencode`, `config opencode --stdio` | Generated only | `internal/cli/setup.go` tests |
| Kiro | `config kiro --reader` | Generated only | `internal/cli/kiro_test.go` |
| ZCode | `config zcode` | Generated only | `internal/cli/setup.go` |
| Antigravity, Cline CLI, Cline for VS Code, Copilot CLI, Cursor, Devin Local, Gemini CLI, JetBrains, Qwen Code, Vibe, VS Code, Windsurf, Zed | Individual and bundled local profiles | Generated only | `internal/cli/local_profiles_test.go`, `desktop/agents_test.go` |

## What is not covered here

- **MCP protocol behaviour** is verified by the in-memory transport tests
  (`internal/server/correctness_*_test.go`, `review3_test.go`), not by every
  client's own MCP implementation.
- **Live hook sessions** were not recorded for Gemini, Copilot, Vibe or Cursor.
  The installer tests prove the settings merge, backup and uninstall only.
- **Desktop compatibility** depends on the client and scope. One project can
  write project settings for Claude Code, Codex, Kiro, OpenCode and Qwen Code.
  All workspaces supports additional user settings on tray platforms.
  A detected Windows installation of Claude Desktop can use guided setup.
  Existing entries and file permissions can change the action offered.
