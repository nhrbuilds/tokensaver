# Connect a coding agent

[Overview](../README.md) · [Tool reference](reference.md)

## The hook path (no MCP needed)

For condensing command output, the simplest setup is the PreToolUse hook. It
does not register any MCP server and adds nothing to the model's context.

```sh
tokensaver init --agent claude    # merges into ~/.claude/settings.json
tokensaver init --agent claude --scope project   # into .claude/settings.json
tokensaver init --agent codex     # merges into $CODEX_HOME/hooks.json or ~/.codex/hooks.json
tokensaver init --agent vibe      # appends a [[hooks]] table to ~/.vibe/hooks.toml
tokensaver init --agent vibe --scope project     # into .vibe/hooks.toml (trusted folders only)
tokensaver init --agent claude --uninstall
```

`init` is idempotent, backs up the previous file to `<file>.bak`, writes
atomically and touches no other entry. With the hook installed, the agent's
shell commands are transparently rewritten to `tokensaver run …`; see the
[command guide](commands.md#how-the-hook-works) for the safety rails and
[CONTRIBUTING.md](../CONTRIBUTING.md) for the filter format.

Claude Code receives the rewritten command as `updatedInput` with no
permission decision, so your normal approval settings apply unchanged. Codex
requires an explicit `allow` on the hook reply before it accepts an updated
command, and Cursor's reply carries `permission: "allow"`. For these two the
hook rewrites only lines made entirely of read-only commands (`ls`, `grep`,
`find` without actions that write or execute, `git status/log/diff/show` and
a few others) with no redirects, pipes, expansions or assignments. Everything
else runs as written, under the agent's own approval flow.

A read-only command still runs as written when it could read more than the
workspace: a path outside it (absolute, `..` or through a symlink), a file that
usually holds credentials (`.env`, keys, `.ssh`, `.aws` and similar), a
recursive `grep` over a tree that contains one, or a workspace that is your home
directory or `/`. `git` commands run as written when configuration would make
git run a program (`diff.external`, textconv, `core.fsmonitor`, clean filters
for `status` and `diff`, a repository pager, signature display, a
`post-index-change` hook), when the repository has submodules or starts above
the workspace, and, for `diff`, `log` and `show`, when a secret file is
tracked. A global Git LFS setup therefore stops `status` and `diff` rewrites.

Vibe reads its hooks from `hooks.toml` files and applies the rewrite through
its `pre_tool` hook, taking a missing decision as allow, so no permission
decision is sent there either. The installed matcher is `re:bash|process_start`,
covering foreground and background shell commands. Three Vibe specifics:

- Vibe reads `hooks.toml` when a session opens, so open a new session after
  installing.
- Project scope (`.vibe/hooks.toml`) applies only in trusted folders; user
  scope (`~/.vibe/hooks.toml`) applies everywhere.
- A failing hook lets the command proceed (Vibe fails open), the same
  contract tokensaver's other hooks already follow.

Two Codex limitations, verified against Codex CLI 0.169.0:

- When the `unified_exec` feature is enabled (the default), Codex runs shell
  commands through a freeform exec tool that does not fire `PreToolUse` hooks
  at all (openai/codex#23411), so the hook path silently does nothing. Disable
  it in `~/.codex/config.toml` if you want hooks to fire:

  ```toml
  [features]
  unified_exec = false
  ```

- Current Codex builds fire the hook but do not yet apply `updatedInput`
  command rewrites; support is being added upstream (openai/codex#20527).
  Until it ships, Codex runs the original command and tokensaver's hook reply
  is safely ignored — the same limitation affects every tool that uses this
  hook contract, including rtk. When it lands, the hook starts working with no
  configuration change.

### Approval rules for rewritten commands

A rewritten command is `tokensaver run …`, which matches no default Bash allow
rule, so each one asks for approval like any new command. To approve them
automatically, add this to `permissions.allow` in your **user** Claude
settings (`~/.claude/settings.json`):

```json
"permissions": { "allow": [ "Bash(tokensaver run *)" ] }
```

Two caveats, both verified against Claude Code 2.1.341:

- The rule auto-approves **every** command the agent runs through the
  wrapper, not just the ones you would have approved — that is why `init`
  prints the rule as a note instead of adding it for you.
- A rule placed in **project** settings (`.claude/settings.json`) is ignored
  until you accept Claude Code's workspace trust dialog for that directory.
  User settings are honored immediately.

## Compatibility ladder: hook → MCP → rules file

Agents differ in what they let a tool inject, so tokensaver has three
integration paths. Pick the first one the agent supports; each one works
alone.

| Path | Agents | Adds to context | Works on Codex today |
| --- | --- | --- | --- |
| Hook (`init`) | Claude Code, Codex (limits above), Vibe | nothing | partially (#20527) |
| MCP (`init --mcp` or any client's MCP setup) | every MCP client | tool definitions only | yes |
| Rules file (`rules`) | every agent that reads AGENTS.md/CLAUDE.md | a short instruction block | yes |

MCP setup registers `condense`. Shell commands are optional. To enable
them in a trusted project, add `--shell` during setup. The shell operation
uses the CLI's filter registry and recall store.

```sh
tokensaver init --mcp --agent claude      # .mcp.json in the project
tokensaver init --mcp --agent codex       # marked block in CODEX_HOME/config.toml
tokensaver init --mcp --agent opencode    # opencode.json in the project
tokensaver init --mcp --agent kiro --yes  # .kiro/settings/mcp.json in the project
tokensaver init --mcp --agent claude --uninstall
```

This installer writes project settings for Claude Code, [Kiro CLI](reference.md#kiro-cli) and OpenCode
and user settings for Codex. It backs up existing files before writing
and refuses to replace custom registrations.

On OpenCode 2.4.6, a local project entry worked in a new session even when
`opencode mcp list --standalone` printed `No MCP servers configured`. Validate
a call in the project directory. Use `opencode debug config --standalone`
to check which file was loaded. Keep its output private, as a configuration
can contain credentials. With the built-in `execute` tool, a direct lookup
can avoid a separate discovery step.

```js
return await tools.tokensaver.condense({op: "read", path: "README.md", match: "tokensaver"})
```

Use a short literal that you know is in your file. For a familiar search term,
built-in grep used approximately the same total input in the [free-model comparison](../benchmarks/RESULTS.md#opencode-free-models).

The rules-file path asks the agent itself to route verbose commands through
`tokensaver run`, which works on any agent that reads a rules file —
including ones with no hook or MCP support:

```sh
tokensaver rules                       # AGENTS.md in the project
tokensaver rules --agent claude        # CLAUDE.md (also: gemini, cursor, windsurf, cline, codex, opencode, kiro, vibe)
tokensaver rules --file MY-RULES.md    # any other rules file
tokensaver rules --uninstall           # remove the marked block again
```

`tokensaver rules --agent codex --print` prints the guidance without touching
a file. Codex favors one native shell call or a local `brief` for test
logs with source. Claude favors Grep for a known literal and an MCP batch
for a verbose log plus code. OpenCode gets the direct batch call syntax.
All three ask for missing context and fresh verification. These instructions
guide the model. They do not change tool permissions or intercept calls.

`rules` manages a single marked block and backs up the previous file.
Codex and OpenCode share `AGENTS.md`. Installing the second replaces the
first block. Use the generic `tokensaver rules` for a shared project, or
choose separate files with `--file` where your client supports them.
Use `--dry-run` to review changes. Keep personal instructions outside
the managed block.

## Optional provider API launcher

For agents that support a provider base-URL override, the optional API proxy can
be used without MCP:

```sh
tokensaver proxy start
tokensaver launch --agent claude
```

See [the provider proxy reference](reference.md#provider-api-proxy-and-delegation)
for `launch`, per-session routing, worker delegation and safety limits. The OpenAI-compatible provider path has
been verified against a live provider; the Anthropic worker path is
shape-verified only.

## One-time agent setup

In Desktop, open **Agents**. On Linux or Windows choose **All workspaces**
to follow the current folder. Select **Set up** to review the destination,
access and generated configuration before creating or updating settings.
Existing files get a backup before edits. Claude Code user registration
uses its own CLI when available. **Save profile** writes a separate file
for import or manual merging. It never overwrites an existing file.

The bridge can read private files in the folders it registers.
Only open workspaces you trust. Use **One project** instead to limit the
server to a specific folder. A configured entry does not prove a live connection.

Use **Find an agent** to search both detected and undetected clients. The
same choices are available for project and tray profiles. A host may start
its MCP process outside the project. If the agent cannot read the expected
file, use a fixed profile and verify the folder before granting access.

- [Kiro IDE and CLI](https://kiro.dev/docs/mcp/configuration/) share `~/.kiro/settings/mcp.json`. On Linux, TokenSaver also checks `~/.kiro/Kiro/kiro` and `~/.local/bin/kiro-cli` when the launchers are outside the desktop search path. **Detected** refers to the local installation or settings. Check your login with `kiro-cli whoami` and the active profile with `kiro-cli mcp status --name tokensaver`. Kiro custom agents must load MCP settings to use the server.
- [MiniMax Code](https://github.com/MiniMax-AI/minimax-code/blob/main/packages/local-runtime-v2/docs/project-mcp.md) supports local project MCP. Choose **Agents → One project → MiniMax Code → Set up** or run `tokensaver config minimax-code --stdio` from the project and merge its entry into `.mcp.json`. Claude Code reads this file too. Keep the absolute path local. Restart the session and ask MiniMax to read the first line of README.md with TokenSaver. Direct stdio works with the tray off. If your client version does not load project settings, use its manual MCP settings. No command hook is installed.
- [Qwen Code](https://qwenlm.github.io/qwen-code-docs/en/developers/tools/mcp-server/) supports user settings and project overrides.
- [Cline](https://docs.cline.bot/mcp/mcp-overview) has separate entries for its CLI and VS Code extension. Configure the one you use.
- [Devin Local](https://docs.devin.ai/desktop/devin-local/customizations) and [Devin CLI](https://docs.devin.ai/cli/extensibility/mcp/configuration) use local MCP settings. [Windsurf](https://docs.devin.ai/windsurf/plugins/cascade/mcp) can share that file. Check for an existing entry before merging. This profile does not connect cloud sessions to your machine.
- [Zed](https://zed.dev/docs/reference/all-settings#context-servers) uses `context_servers`. [Antigravity](https://antigravity.google/docs/mcp/) and [ZCode](https://zcode.z.ai/en/docs/mcp-services) use their own MCP settings screens. Open **Manual setup** for the matching profile and instructions.

Open Desktop or run `tokensaver tray`. It stays running while each client uses its own local
stdio bridge. The bridge registers the project and handles its private
authentication automatically. No key copying or per-project MCP config is
needed when the client launches the bridge in its workspace.

From the TokenSaver checkout after the [quick start](../README.md#try-it-in-a-minute), run the tray and the command for your client. If you installed a package, substitute the absolute path to its executable.

```sh
./build/tokensaver tray
codex mcp add tokensaver -- "$PWD/build/tokensaver" bridge --auto
claude mcp add --scope user --transport stdio tokensaver -- "$PWD/build/tokensaver" bridge --auto
opencode mcp add --global tokensaver -- "$PWD/build/tokensaver" bridge --auto
```

For OpenCode V2, use the following generated profile to set legacy protocol
and disable shared connections explicitly. Local bridges must have the
working directory of the project.

```sh
./build/tokensaver config opencode --auto
./build/tokensaver config zcode --auto
./build/tokensaver config claude-desktop --auto
./build/tokensaver config all --auto --output /tmp/tokensaver-agents.json
```

Merge each generated profile into the corresponding client's global settings
(see the table below). Restart or reconnect the client. Claude Code requires
workspace trust. ZCode can request separate permission when the agent first
calls an MCP tool.

Claude Desktop's automatic profile asks for the workspace through MCP.
When a desktop host advertises several workspace roots, provide the absolute
`project` path on the tool call to select one. With no advertised roots, the
same argument can select an existing registration. For example, ask the
agent to call the condense tool with `{"op":"read","path":"README.md"}`
and project `/work/shop`. Register a previously unopened directory once with
`tokensaver projects add /work/shop`, or open it with a workspace-aware
client. No config file changes are needed. This fallback requires a previous
registration to prevent file access in unrelated directories.

Use `tokensaver projects list` to inspect registrations and
`tokensaver projects remove DIR` to revoke one. Automatic registration
remains blocked for a revoked path until `tokensaver projects add DIR`
explicitly grants it again. The bridge rejects broad automatic roots such
as the home directory, its ancestors and the system temporary directory.

## Fixed project profiles on the shared tray

Run the executable from a stable location. The examples use the source build from the TokenSaver checkout. On Windows the icon appears in the notification area, sometimes under hidden icons. On Linux the tray uses a D-Bus StatusNotifier host such as KDE Plasma. The binary embeds the icon. No installer, root privileges or extra daemon is required.

```sh
./build/tokensaver --help
./build/tokensaver tray
./build/tokensaver config zcode --tray --root /work/shop
./build/tokensaver config codex --tray --root /work/shop
./build/tokensaver config claude --tray --root /work/api
./build/tokensaver config claude-desktop --tray --root /work/api --name tokensaver-api
./build/tokensaver config opencode --tray --root /work/web
./build/tokensaver projects list
```

Desktop and `tokensaver tray` share one tray per user and port. They verify
the running tray using a local challenge before reusing it, even if no project
is registered. If an older version cannot answer, quit that tray once and start
the new one. An unrelated server is left alone. Direct stdio profiles keep
working without the tray.

When Desktop owns the default tray, **Open window** restores your current
page or reopens the app. **Connect an agent**, **View activity** and
**Settings** open those pages in the same window. These shortcuts do not
edit settings. An open confirmation dialog stays open until you finish it.
The standalone CLI and custom-port trays have no window shortcuts.

Choose **Quit TokenSaver…** to open a system confirmation. Confirm to stop
the shared server and close linked Desktop windows. Cancel or dismiss the
dialog to keep running. The dialog counts only sessions on this shared
server. Independent CLI commands continue running. For a standalone Linux
CLI tray, install KDialog, Zenity or Xmessage to show the dialog. The Linux
Desktop build uses GTK directly.
Closing the window leaves the tray running. Reopening Desktop starts it again
if needed. For terminal logs and byte metrics start a new tray with
`tray --foreground`. The program does not change your desktop startup settings.

The badge counts initialized MCP sessions across registered projects. One application
may open several sessions. The count refreshes every 250 ms, disappears at zero
and shows 99+ above 99. Closing or revoking
a session removes it, and abandoned sessions expire after 30 minutes of inactivity.

The tray menu also counts distinct products across this tray, direct stdio
servers and local provider proxies. It shows separate MCP and proxy product
counts, raw sessions and sockets, and up to three recently seen product
names. A product using both routes appears once in the overall count.
Unidentified connections are shown separately. A proxy socket can stay open
between requests. A stateless request or a connection shorter than the sample
interval may never appear.

Direct stdio and proxy processes refresh private snapshots under
`~/.tokensaver/live/`. They contain counts and known product names, never raw
client headers. Snapshots are independent of usage history. They disappear
on normal shutdown and are ignored after 15 seconds without a refresh.
Recent names are held in memory for the tray session.

Each `config AGENT --tray` registers the specified directory and prints a snippet. Use an existing project path. The default is the current directory. Every client connects to the same Streamable HTTP URL, `http://127.0.0.1:8765/mcp`, with a separate bearer key per project. Registrations persist in `~/.tokensaver/projects/<port>`. No restart is required to add a project. There is no configured project count limit. The tray processes up to 16 requests concurrently and queues additional work.

Fixed-root profiles are useful when you want to bind a connection to one specific project. For multiple fixed roots in a global config, use a distinct `--name` per root. Global entries can make every registered tool available in every chat. A connection always uses the configured root, even if the agent switches directories. Avoid registering your home directory or a common ancestor of unrelated projects. Files inside a root, including secrets, may be readable by that project's agents.

```sh
./build/tokensaver projects remove /work/shop
./build/tokensaver config all --tray --root /work/web --output /tmp/web-agents.json
./build/tokensaver config codex --tray --root /work/web --output /tmp/web-codex.toml
./build/tokensaver config zcode --tray --root /work/web --output /tmp/web-zcode.json
```

Removal revokes new requests for that project and leaves its source files intact. Remove any stale fixed-profile entries as needed. Registering again creates a new key. A bridge launched later for the same path will use its current registration. To change ports, pass the same `--port` to tray, config and projects commands before positional paths.

### Connecting agents

Keep credentials private. Avoid committing generated files or sharing their contents. `--output` creates a new private file and refuses to replace an existing file. Merge a single snippet with existing settings. The `all` JSON bundle is for reference or automation. Each client consumes only its own section.

| Agent | Where to put the generated snippet |
| --- | --- |
| [ZCode](https://zcode.z.ai/en/docs/mcp-services) | Settings → MCP Servers → New → JSON → Full configuration. Paste the whole `config zcode` JSON, choose User for an automatic profile or Workspace for a fixed profile, save and verify the connection. |
| [Claude Code](https://code.claude.com/docs/en/mcp) | Use the global CLI registration above, or merge a fixed `config claude` profile into a private project `.mcp.json`. Approve the server when prompted. |
| [Claude Desktop](https://modelcontextprotocol.io/docs/develop/connect-local-servers) | Merge `config claude-desktop` into `claude_desktop_config.json` and restart. Tray mode launches a small stdio bridge from this same executable. |
| [Codex CLI and Desktop](https://developers.openai.com/codex/mcp/) | Merge `config codex` TOML into a trusted project's `.codex/config.toml` or `~/.codex/config.toml`. `--format json` or a .json output exports the equivalent data for tooling. |
| [OpenCode](https://opencode.ai/docs/mcp-servers/) | Merge the automatic profile into your global `opencode.json` and reconnect. |

For an agent that expects a local command, use `config AGENT --bridge --root DIR` to relay stdio to the tray. Keep the executable at the generated path. For clients that run in a VM or remote environment, loopback refers to that environment. Run tokensaver in the same environment as the client.

Confirm that the client lists the single `condense` tool and that [`analytics`](analytics.md) is reachable through it. Ask it to call the read op on a known relative path and verify the tool trace. For historical OpenCode and ZCode connection tests, see [test results](../benchmarks/RESULTS.md). Tool discovery and retries can consume more tokens than the tool saves.

## Single-project and stdio modes

```sh
./build/tokensaver                             # foreground HTTP for this directory
./build/tokensaver start --root /work/shop --port 8766
# In another terminal, for the second example
./build/tokensaver config zcode --root /work/shop --port 8766
./build/tokensaver config all --stdio --root /work/shop
```

Running without arguments now starts foreground HTTP. Use explicit `serve` for existing stdio integrations. The single-project server uses private keys in `~/.tokensaver/endpoints`. Omit `--tray` when generating its profiles. Pick different ports if running both modes. Both HTTP modes disable shell execution and disk result caching. The standalone `--stdio` profiles and the single-project Claude Desktop profile launch their own read-only server and work without a running HTTP endpoint.

## Codex quick start

Put the binary on the shell PATH or use its absolute path. Merge the short
[Codex instructions](../examples/codex/AGENTS.md) into your project's AGENTS.md.
This setup uses the client's existing shell and requires no MCP registration.
Use native `rg` for precise searches. For a known log and source file, prepare
a [first prompt](reference.md#prepare-a-first-prompt) with `tokensaver brief
--test-log run.log src/cart.go`. Review the output before sending it to
Codex. During a session, the agent can run the same command in one shell call.


### Optional Codex MCP configuration

`tokensaver init --mcp --agent codex --yes` installs a stdio entry in
`$CODEX_HOME/config.toml` (by default `~/.codex/config.toml`). The default
profile supports reads and, when enabled, analytics. Command execution
requires an explicit `--shell` or interactive approval. `--uninstall` removes
the managed block. Edited or unmarked entries require manual review.
Claude Code, Kiro and OpenCode use project settings. OpenCode setup retains
existing flat server maps and uses `mcp.servers` for new profiles.

To check a registered project on the tray use
`tokensaver doctor --tray --root /work/shop --port 8765`. Replace `--tray`
with `--http` for a standalone server. Both require an authenticated MCP
session, discovery and a read. The ordinary `doctor` command treats a
missing tray as optional. A successful check verifies local connectivity.
Client permissions and settings still require a tool call from that client.

Start with the [shell setup](#codex-quick-start) for Codex CLI. In the
[paired CLI pilot](../benchmarks/RESULTS.md#paired-cli-repairs), using
MCP first increased total Codex tokens on two of three tasks. Generate
a smaller profile with `tokensaver config codex --stdio --batch-only --root /work/project`.
This keeps the read and batch ops only, with the same limits as `read` and
optional per-file filters. A sample call follows.

```json
{"op":"batch","files":[{"path":"build.log","match":"error"},{"path":"price.go","max_lines":40}]}
```

### Suggested AGENTS.md or CLAUDE.md instruction

> Reuse unchanged evidence. Use native search for one literal. Batch related
> reads when useful. Get the missing lines from the original whenever a result
> is incomplete. Always run fresh checks after changes.
