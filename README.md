<p align="center">
  <img src="assets/icon.png" alt="tokensaver icon" width="128" height="128">
</p>

# tokensaver

TokenSaver gives coding agents the relevant lines from large files, logs and
command output. Prepare a focused first prompt, connect your agent to a local
Model Context Protocol (MCP) server, or use the CLI on its own.

Use **Desktop** to connect an agent, check its activity and review estimated
savings. The **CLI** offers the same local tools for terminals and scripts.

**How much can you save?** In a [24-task synthetic benchmark](#how-much-does-it-save),
we compared prepared prompts with ordinary questions in Codex CLI and Claude
Code. The **median reduction was 53.85%** per task. Across all sessions
combined, usage fell **61.72%**. Two tasks used **more** tokens.

**These results are not a guarantee.** Your savings can be higher, lower,
zero or negative.

[Quick start](#try-it-in-a-minute) · [Desktop](#desktop) · [Install the CLI](#install-the-cli) · [Connect an agent](#connect-an-agent) · [Measure savings](#check-your-savings)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/desktop-dark.png">
  <img src="assets/desktop-light.png" alt="TokenSaver Desktop showing daily savings, agent and method filters, live MCP connections and recent calls" width="1080">
</picture>

*TokenSaver Desktop overview rendered on Linux with seven days of simulated activity. The dashboard estimates output savings from byte counts.*

## What you can do

- Search for a literal across a large file and return whole lines with their original line numbers.
- Read up to 16 files in one call, inspect declarations or locate a failing test.
- Condense supported commands and use a recall ID to check what was left out.
- Track calls, cache hits and estimated output savings by project.

## What it can’t do

- **Cloud workspaces can’t reach your local TokenSaver server.** This applies
  across agents, even when you start the cloud task from a desktop app.
  A cloud-hosted model works fine when the agent runs its tools on your computer.
- Installing an MCP server doesn’t make an agent use it. Built-in tools stay
  available. The optional hooks cover specific commands and clients.
- A short result can miss context. Check the original lines or full command
  output before relying on a diagnosis or making a change.
- The dashboard estimates the change in tool output. It can’t measure your
  entire model conversation or predict your bill. A small file or a targeted
  search may already be cheaper than asking for a summary.

[CLI and MCP reference](docs/reference.md) · [Worked examples](docs/examples.md) · [Benchmarks](benchmarks/RESULTS.md) · [Development](docs/development.md) · [Brand assets](docs/brand.md)

## Supported platforms

| Platform | Desktop app with CLI | CLI only |
| --- | --- | --- |
| Linux | x64: AppImage, DEB, RPM (GTK 3 and WebKitGTK 4.1) | amd64 and arm64 release binaries |
| Windows | x64 MSI or portable EXE/ZIP (WebView2 Runtime) | amd64 and arm64 release binaries |
| macOS | Experimental universal `.app` ZIP for Apple silicon and Intel, direct stdio and menu bar savings | amd64 and arm64 release binaries |

For packaged builds, choose one download from [GitHub Releases](https://github.com/nhrbuilds/tokensaver/releases)
when available. If there is no release for your platform, use the
[CLI build below](#try-it-in-a-minute) or [build Desktop](docs/development.md#desktop).
The [verification matrix](docs/verification.md) distinguishes local tests,
CI checks and unverified platforms. See [client compatibility](docs/compatibility.md)
for what each integration has actually demonstrated.

**Trying a development build?** Open [GitHub Actions](https://github.com/nhrbuilds/tokensaver/actions/workflows/ci.yml),
select a successful run on `main`, and scroll to **Artifacts**. Sign in to
download `desktop-Linux`, `desktop-Windows-Installer` (MSI and EXE),
`desktop-Windows` (portable ZIP), `desktop-macOS` or the matching
`cli-` artifact. Unzip the outer archive first. For a standalone CLI on Linux
or macOS, run `chmod +x tokensaver` in the extracted directory. CI artifacts
expire after seven days. Prefer a tagged release for everyday use.

## Try it in a minute

Use Go 1.27.5 or newer to match the release toolchain. Run these commands
from the repository root.
The first build downloads Go modules and creates `build/tokensaver` (on
Windows, `build\tokensaver.exe`). On Linux or macOS, `make` also builds the CLI here with cgo disabled.

```sh
go build -o ./build/ ./cmd/tokensaver
./build/tokensaver doctor --no-cache --inspect
./build/tokensaver read --match "How much does it save?" README.md
```

In PowerShell, use `.\build\tokensaver.exe` for the source-built CLI.
Release packages go in `dist/`. See the [repository layout](docs/development.md#repository-layout)
for the source directories.

Look for `ok MCP stdio session (condense read)` in the doctor output. Optional
tray and hook warnings are normal on a fresh install. The last command prints
matching lines with their source positions. Neither command registers an agent.

To try the workflow measured in the session benchmark, run this in the same folder.

```sh
./build/tokensaver brief --auto --task "Which Go version does go.mod require?"
```

Review the draft, then paste it into your agent. This command works locally
without an account or MCP setup. For your own project, run it there with a
question that names a file or function. [More examples](docs/examples.md).

## Desktop

Desktop includes the CLI and MCP server. Linux and Windows also include a
tray. Open the app from your launcher or run it without arguments. Pass
`version`, `doctor` or `serve` to work from the terminal. Use `start` for
foreground HTTP. Choose **Take a tour** in the sidebar for a walkthrough at any time.

| Platform | Installation |
| --- | --- |
| Linux AppImage | Keep the file in a permanent folder. Run `chmod +x tokensaver-desktop_*.AppImage`, then `./tokensaver-desktop_*.AppImage`. Append `doctor --no-cache` to check the CLI. |
| Debian or Ubuntu | Run `sudo apt install ./tokensaver-desktop_*_amd64.deb`. |
| Fedora | Run `sudo dnf install ./tokensaver-desktop_*_x86_64.rpm`. |
| Windows x64 | Run the `tokensaver-desktop_*_windows_amd64.msi` installer or open the matching portable EXE. |
| macOS 13+ | Extract `tokensaver-desktop_*_darwin_universal.zip`, move `TokenSaver.app` to Applications, then open it. |

**Windows x64**

1. For a regular install, download the **desktop MSI**. Close TokenSaver from
   the tray before upgrading. The installer checks for the
   [WebView2 Evergreen Runtime](https://developer.microsoft.com/microsoft-edge/webview2/).
   If it is missing, install the runtime and run setup again.
2. Choose whether to add a desktop shortcut or start the tray at sign-in.
   Both are optional. Click **Install**, then **Finish**.
3. Open **TokenSaver** from Start. Open a new terminal to use
   `tokensaver version`. The installer adds the app to your user PATH.
   To uninstall, quit the tray and use **Settings → Apps → Installed apps**.
   Your settings, history and agent configurations stay on disk.

**Prefer portable?** Save `tokensaver-desktop_*_windows_amd64.exe` in a
permanent folder, optionally rename it to `tokensaver.exe`, then open it.
The ZIP includes that same app and the license notices. From the extracted
folder, run `.\tokensaver.exe version` in PowerShell to verify it. Portable builds
leave PATH and shortcuts alone. Files beginning with `tokensaver_` are
CLI-only. When switching between installations, update any agent settings
pointing to the old executable.

Windows downloads are unsigned and may trigger a publisher warning.
Use the project's GitHub release and verify the SHA-256 checksum before
running a download.

**macOS security.** The experimental app is ad-hoc signed for local integrity.
It has no Apple Developer ID signature and is **not notarized**. If macOS
blocks it, verify the download and only proceed if you trust its source.
After trying to open it, see **System Settings → Privacy & Security → Open
Anyway** if available. Follow [Apple’s guidance](https://support.apple.com/en-us/102445).
You can also [build locally](docs/development.md#desktop).
For a CLI check, run `/Applications/TokenSaver.app/Contents/MacOS/tokensaver version`.

Choose one package. The DEB and RPM install `/usr/bin/tokensaver` and a
desktop launcher. For an AppImage, run `./tokensaver-desktop_*.AppImage install-launcher`
once from its permanent folder to add the menu entry and dock icon. Run the
command again if you move the file. All Linux desktop formats require GTK 3 and WebKitGTK 4.1.
If FUSE is unavailable, set `APPIMAGE_EXTRACT_AND_RUN=1` for the AppImage.
Keep the app at the same path after configuring agents. If upgrading from
the two-file preview, regenerate profiles that reference the previous path.
[Build instructions and system requirements](docs/development.md#desktop).

### First run

[Find your agent and its settings file](#agent-setup-table) or choose **Take a tour** in the sidebar.

1. **Open Agents.** On Linux and Windows, **All workspaces** follows your
   agent’s local folder automatically. Keep the tray running and only open
   folders you trust. On macOS, or to restrict access to a single folder,
   choose **One project** and select that folder.
2. **Find your agent.** Choose **Set up**. Check the access and destination.
   Select **Create file**, **Update settings** or **Connect Claude Code** to confirm. If you see
   **Save profile** instead, save the file and import or merge it in your
   agent using the [setup table](#agent-setup-table). No terminal required.
3. **Open or restart the agent yourself.** Open the same project, approve
   TokenSaver if prompted and start a new chat. In Claude Code, check `/mcp`.
4. **Try a read.** Choose **How to use** (or **Try a prompt** after saving a profile). Copy the prompt into the agent. Check the tool call and compare
   its answer with the file. Refresh **Activity** to see recorded calls.

**Detected** means TokenSaver found the app or its settings. **MCP in user
settings** and **MCP configured for this folder** tell you where the entry
was saved. **Connected via** shows a live MCP session, proxy connection or both.
Check **Activity** for actual calls. If the list is empty, select **All agents**
and **All methods**, then ask your agent to use a TokenSaver tool explicitly.

**Settings → Diagnostics → Run checks** tests TokenSaver locally with a
temporary folder. Only a call from your agent verifies its setup.

Desktop starts or reuses the tray where available. Linux needs a StatusNotifier
host such as KDE Plasma for the tray. Direct stdio connections work without it.
Closing the window keeps the shared server running. Right-click the
Desktop tray icon and choose **Open window** to reopen or restore it.
**Connect an agent**, **View activity** and **Settings** take you straight
to those pages. The menu shows distinct recognized agents, MCP and proxy
counts, and the last three names seen. One agent using both routes counts
once overall. The badge counts sessions on the shared MCP server.
**Settings → Shared server** shows the same details in the window: status,
address, sessions, lifetime savings and each connected agent with its
route, connections, start time and today's calls. **Test connection**
checks the shared server and a direct connection separately using a temporary folder.

**Lifetime savings** appear in the Linux and Windows tray menu. On macOS,
the menu bar shows a compact estimate while Desktop is open. Click the
icon to see what the estimate represents or to restore the window.
For the detailed count, select **All time** in Usage. Mac agents still use
direct stdio and can continue working after Desktop quits.

The estimate refreshes every ten seconds across all projects with local
history. It counts net output bytes saved on comparable calls, divided
by four. Larger results subtract from savings. Clearing analytics resets
the history. This estimate excludes prompts, reasoning and billing.

The standalone CLI tray only serves connections. For window shortcuts,
start Desktop first. If another tray already owns the default port, wait
until active work finishes, choose **Quit TokenSaver…** in that tray, confirm the system dialog, then
launch Desktop.

## Install the CLI

Build from source above, or use a published release when available. The CLI
needs no desktop runtime. Download `tokensaver_1.0.0_linux_amd64` (substitute
your platform and architecture, add `.exe` on Windows) and its `.sha256`.
Compare the checksum before running the file. On Linux, for example,

```sh
sha256sum -c tokensaver_1.0.0_linux_amd64.sha256
chmod +x tokensaver_1.0.0_linux_amd64
./tokensaver_1.0.0_linux_amd64 version
```

On macOS use `shasum -a 256 -c tokensaver_1.0.0_darwin_arm64.sha256` for Apple
silicon. In PowerShell compare the output of
`Get-FileHash .\tokensaver_1.0.0_windows_amd64.exe -Algorithm SHA256` with
the digest in the matching checksum file. Adjust the architecture as needed.
After verification, rename the binary to `tokensaver` (`tokensaver.exe` on
Windows) in a permanent folder.

From the checkout root on Linux or macOS, the [installer](scripts/install.sh)
(`sh scripts/install.sh 1.0.0`) downloads and verifies a published
build into `~/.local/bin`. Omit the version for the latest release. Set
`TOKENSAVER_PREFIX` to change the install prefix. The installer checks a
local checksum receipt before upgrading or uninstalling. If you previously
installed manually, move the old executable aside or use a different prefix.
If you used the default prefix, add `export PATH="$HOME/.local/bin:$PATH"`
to your shell profile and open a new terminal. Check with `tokensaver version`.
For the remaining examples, replace `./build/tokensaver` with `tokensaver`
if it is on your PATH, or use the absolute path to your downloaded file.
If you previously built in the repository root, update your MCP command
to point to the new executable and restart the client.

### Remove TokenSaver

Quit the tray, remove the MCP entry from each client and undo optional
installers with `tokensaver init --agent NAME --uninstall` or
`tokensaver rules --agent NAME --uninstall` using the original scope.
Use `sh scripts/install.sh uninstall` for the script installation, remove the extracted
ZIP contents, Mac app or AppImage, or run `sudo apt remove tokensaver-desktop` or
`sudo dnf remove tokensaver-desktop`. Local history stays under `~/.tokensaver`. For a portable Linux install,
remove the optional [user launcher and icon](docs/development.md#desktop) too.

## Connect an agent

**Open a local project first.** If your agent offers local and cloud sessions,
choose **Local** and open the folder on this computer. A task running in a cloud
workspace can’t use the MCP server on your machine, even with **All workspaces**
enabled. You can still use a cloud-hosted model in a local session.

Pick **Desktop** or **CLI**. If you already connected with **All workspaces**,
skip to [checking the connection](#check-the-connection). The instructions
and table below cover **One project**. The agent starts TokenSaver over
stdio with read access to a fixed folder. No tray or separate server command
is needed. Shell execution and caching stay off.

### Use Desktop

1. Open TokenSaver → **Agents** → **One project**. Select your project folder.
2. Search for your app. Choose **Set up** and check the location, scope and
   optional **View configuration** preview. Choose **Create file** for new
   settings or **Update settings** to add the entry with a backup. **Cancel**
   leaves your settings untouched. A configured agent offers **How to use**.
3. For **Save profile**, review the destination or choose another folder.
   Confirm **Save file**, then import the file or merge the entry in the
   settings shown below. Saving a separate file does not connect an agent.
4. Restart the agent in the same project and [try a read](#check-the-connection).

On Linux and Windows, **All workspaces** can also use **Connect Claude Code**
when TokenSaver finds the installed Claude CLI. Claude manages its own user
settings. For a fixed folder or for macOS, select **One project**. Use
**More profile options** for a batch-only profile. Only **One project**,
**More profile options** and **Tools** ask for a folder. Each page shows the
folder it uses, with **Change…** and recent folders.

### Use the CLI

1. Open a terminal **in your project**. Check that `tokensaver version`
   reports 1.0.0. If you built from source, replace `tokensaver` below with
   the absolute path to `build/tokensaver` (on Windows, `build\tokensaver.exe`).
2. Run the command for your agent in the table. It **prints** a profile.
   For example, this prints the Codex settings for the current folder.

   ```sh
   tokensaver config codex --stdio
   ```

3. Copy the output to the location in the last column. Create the file if
   needed. In an existing file, merge just the TokenSaver entry, keeping
   the other servers. Update a previous entry instead of adding a duplicate.
4. Reopen the agent, approve the server if prompted and [try a read](#check-the-connection).

### Agent setup table

File paths without `~/` or **User** are relative to your project. **User** settings apply
across projects, so that agent can still read the selected folder in other
chats. Keep absolute machine paths out of shared commits. Desktop may offer
**Save profile** if a file is read-only, uses an unsupported format or already contains the entry.

| Agent | Desktop · One project | CLI · run inside your project | Where to save or merge |
| --- | --- | --- | --- |
| Antigravity | Save profile | `tokensaver config antigravity --stdio` | User · MCP Servers → Copy Config File Path. Edit that `mcp_config.json`. |
| [Claude Code](https://code.claude.com/docs/en/mcp) | Set up | `tokensaver config claude --stdio` | `.mcp.json`. Approve the project server, then check `/mcp`. |
| [Claude Desktop](https://modelcontextprotocol.io/docs/develop/connect-local-servers) | Set up on detected Mac or Windows installs, otherwise Save profile | `tokensaver config claude-desktop --stdio` | User · Settings → Developer → Edit Config → `claude_desktop_config.json`. Fully quit and reopen. |
| [Cline CLI](https://docs.cline.bot/mcp/mcp-overview) | Save profile | `tokensaver config cline --stdio` | User · Cline CLI’s `cline_mcp_settings.json` (default `~/.cline/data/settings/`). |
| Cline for VS Code | Save profile | `tokensaver config cline-vscode --stdio` | User · Cline panel → MCP Servers → Configure → Configure MCP Servers. |
| [Codex Desktop, CLI or IDE](https://developers.openai.com/codex/mcp/) | Set up | `tokensaver config codex --stdio` | `.codex/config.toml` in a trusted project. |
| Cursor | Set up | `tokensaver config cursor --stdio` | `.cursor/mcp.json`. Refresh MCP settings. |
| Devin Local or CLI | Set up | `tokensaver config devin --stdio` | `.devin/mcp_config.local.json`. Devin Cloud cannot reach this local server. |
| [Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) | Set up | `tokensaver config gemini --stdio` | `.gemini/settings.json` |
| [GitHub Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers) | Save profile | `tokensaver config copilot --stdio` | User · `~/.copilot/mcp-config.json` |
| JetBrains AI Assistant | Save profile | `tokensaver config jetbrains --stdio` | User · AI Assistant → Model Context Protocol → Add local server. |
| [Kiro IDE or CLI](https://kiro.dev/docs/mcp/) | Set up | `tokensaver config kiro --stdio` | `.kiro/settings/mcp.json`. Reconnect in Kiro or restart Kiro CLI. |
| [Mistral Vibe](https://docs.mistral.ai/vibe/code/cli/mcp-servers) | Set up | `tokensaver config vibe --stdio` | `.vibe/config.toml` in a trusted project. |
| [MiniMax Code Desktop or CLI](https://github.com/MiniMax-AI/minimax-code/blob/main/packages/local-runtime-v2/docs/project-mcp.md) | One project → Set up | `tokensaver config minimax-code --stdio` | Merge into `.mcp.json`, shared with Claude Code. Reopen the same folder and check `/mcp` in the CLI. |
| [OpenCode Desktop or CLI](https://opencode.ai/docs/mcp-servers/) | Set up | `tokensaver config opencode --stdio` | `opencode.json` or an existing `opencode.jsonc`. Reopen the workspace. |
| Qwen Code | Set up | `tokensaver config qwen-code --stdio` | `.qwen/settings.json` |
| VS Code with Copilot | Set up | `tokensaver config vscode --stdio` | `.vscode/mcp.json`. Approve the server. |
| Windsurf | Save profile | `tokensaver config windsurf --stdio` | User · Cascade → MCP → Open MCP config file. Check for an existing shared Devin entry. |
| [ZCode](https://zcode.z.ai/en/docs/mcp-services) | Save profile | `tokensaver config zcode --stdio` | Settings → MCP Servers → Workspace → New → JSON → Full configuration. |
| Zed | Save profile | `tokensaver config zed --stdio` | User · Zed settings JSON → `context_servers`. |

**Save a profile to a file.** Add `--output profile.json` or, for Codex
and Vibe, `--output profile.toml`. Use a new filename. To generate all 19
profiles, run `tokensaver config all --stdio --output profiles.json`.
Use only the entry for your app. For Codex and Vibe, run the individual
command above to get paste-ready TOML.

<details>
<summary>Optional terminal shortcuts using each agent’s own commands</summary>


In Bash or Zsh, start at the root of your TokenSaver checkout. Replace
`/path/to/project` with the folder you want the agent to read.

```sh
TS="$PWD/build/tokensaver"
cd /path/to/project
```

If installed on your PATH, use `TS="$(command -v tokensaver)"` instead of
the first line. For AppImage, set `TS` to the absolute path of the AppImage.
For the Mac app, use `TS="/Applications/TokenSaver.app/Contents/MacOS/tokensaver"`.

Run the command for your CLI in that same terminal. If you have already
registered TokenSaver, edit the existing entry instead of adding a second one.

**[Claude Code](https://code.claude.com/docs/en/mcp)** · private to this project

```sh
claude mcp add --scope local --transport stdio tokensaver -- "$TS" serve --root "$PWD" --inspect --no-cache
```

**[OpenCode](https://opencode.ai/docs/mcp-servers/)** · project

```sh
opencode mcp add tokensaver -- "$TS" serve --root "$PWD" --inspect --no-cache
```

On OpenCode 2.4.6, `opencode debug config --standalone` showed the project
entry even when `opencode mcp list --standalone` was empty. Confirm a
[real tool call](#check-the-connection) in the project before relying on it.

**[Kiro CLI](https://kiro.dev/docs/mcp/)** · project

```sh
"$TS" init --agent kiro --mcp --yes
```

**[Gemini CLI](https://geminicli.com/docs/tools/mcp-server/)** · project

```sh
gemini mcp add tokensaver "$TS" serve --root "$PWD" --inspect --no-cache
```

**[Codex CLI](https://developers.openai.com/codex/mcp/)** · user-wide, follows the server's working directory

```sh
codex mcp add tokensaver -- "$TS" serve --inspect --no-cache
```

For **Codex** and **Kiro CLI**, the examples use the server's launch directory
as the root. Start in a trusted project. To restrict access to a single
directory, use the agent setup table above. In PowerShell, set
`$TS = (Resolve-Path .\build\tokensaver.exe).Path` before changing directories
and use `"$($PWD.Path)"` for the project path.

**GitHub Copilot CLI, Cline CLI and Mistral Vibe CLI**

- [Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers)
  — enter `/mcp add`, choose local/stdio and name it `tokensaver`. Set the command
  to the binary's absolute path and the arguments to `serve --inspect --no-cache`.
- [Cline CLI](https://docs.cline.bot/mcp/mcp-overview)
  — run `cline mcp add tokensaver -- "$TS" serve --inspect --no-cache` and review the wizard.
- [Vibe CLI](https://docs.mistral.ai/vibe/code/cli/mcp-servers)
  — run `vibe mcp add tokensaver --transport stdio --command "$TS" --arg serve --arg=--inspect --arg=--no-cache`.

Without `--root`, the server reads its launch directory. Verify the working
directory before using a user-wide registration.

</details>

### Check the connection

Start a fresh chat in your project. If it has a README, paste this request.

> Use TokenSaver's `condense` tool with `{"op":"read","path":"README.md","start_line":1,"end_line":1}`. Show me the first line and the tool you called.

Check the **tool trace** for `condense` and compare the answer with your file.
If your project has no README, pick a known text file. If startup fails,
check the executable and project paths, restart the client and run
`tokensaver doctor --inspect --no-cache` inside your project.
A passing doctor check verifies the server locally. The app still needs its
own successful call. A profile in the table means TokenSaver can generate settings.
Live testing varies by client. See [client tests and limitations](benchmarks/RESULTS.md#local-agent-setup-checks).

See the [agent guide](docs/agents.md) for hooks, project selection and client-specific limits.

### Optional shared server

In Desktop, choose **Agents → All workspaces** for a tray profile.
With the CLI, use the same agent ID as the table and replace `--stdio` with `--auto`.

On Linux or Windows, run `./build/tokensaver tray` once per login and print an automatic profile with
`./build/tokensaver config codex --auto` (substitute your app's profile name).
Use it **instead of** the stdio profile above. The tray defaults to port 8765. The bridge selects a project
and handles authentication. [Shared tray and multiple projects](docs/agents.md#one-time-agent-setup)

For a single project over HTTP, run `./build/tokensaver start --root /work/shop`
and keep it running. In a second terminal run
`./build/tokensaver config codex --root /work/shop`. The generated profile includes
the private authorization header. A URL alone is insufficient.
[HTTP setup](docs/agents.md#single-project-and-stdio-modes) · [Optional command hooks](docs/agents.md#the-hook-path-no-mcp-needed)

## Recommended workflows

| Task | Where to start |
| --- | --- |
| Find an exact string | `tokensaver read --match "timeout" app.log` |
| Read a range | `tokensaver read --start-line 10 --end-line 18 main.go` |
| Diagnose a test failure | `tokensaver run go test ./...` preserves the command status |
| Check omitted output | `tokensaver recall ID` when an ID is available, or inspect the original |
| Preview a literal replacement | `tokensaver patch replace --match OLD --with NEW file.txt` prints a diff without editing the file |

**Suggested instruction for your agent**

> Use TokenSaver for large reads, logs and repetitive command output. Prefer
> a narrow search for small questions. Check the original lines whenever a
> result is partial, ambiguous or missing evidence needed for a decision.
> Preserve file locations, failure messages and exit status.

See [worked examples](docs/examples.md), [command support](docs/commands.md)
and the [evidence contract](docs/evidence.md). The optional `ask` command
can send a reviewed prompt to an installed agent and consume provider quota.

## Check your savings

In **Overview**, choose an agent and a date range. Select **Est. tokens saved**,
**Tool calls**, **Cache hits** or **Errors** to change the chart. Hover over a
date or focus the chart and use the arrow keys for the breakdown. **Activity**
shows the chart above the latest 100 matching calls. Select an agent under
**Overview → Agents** to open its activity directly.

You can track savings without adding projects. Overview and Activity
always include every folder. Choosing a folder for Tools or One project
does not change them. Hover over a tool name to see the folder when
known. Calls with no folder name still count toward your totals.

The MCP setup label shows where the agent’s settings entry was found.
**Connected** means a live MCP session or proxy connection was observed.
Neither guarantees that the agent used a TokenSaver tool. Look in **Activity**
for actual calls. Choose **All methods** to filter by MCP, hook, CLI or proxy.

**Settings → Usage → Group by → Method** shows where savings came from. Only successful
proxy edits with a measurable reduction count toward savings. Forwarding a
request unchanged adds a call but no savings. Proxy traffic has no project
identity, so it appears only in global totals. An agent’s own built-in
operations are invisible unless they pass through a TokenSaver integration.

**Unattributed** includes older records, manual CLI calls and unidentified
clients. **Unknown** means the method was not recorded. Upgrade the binary,
restart the shared server and proxy if used, then reconnect your agents.
If **Agents** reports a stale Claude Code or Codex command hook, run
`tokensaver init --agent claude` or `tokensaver init --agent codex` using
the current CLI. This repairs a generated hook pointing at a missing binary.
Review custom entries manually. Restart the agent after making changes.

For an existing OpenCode command hook, run `tokensaver init --agent opencode --yes`
and restart OpenCode. MCP-only users can skip this step.

```sh
./build/tokensaver analytics                          # Today, this week, this month and all time
./build/tokensaver analytics --root .                 # This project
./build/tokensaver analytics --effectiveness          # Successes, retries and estimated savings over 7 days
./build/tokensaver analytics --by impact              # How often output got smaller or larger
./build/tokensaver analytics --period month --by day  # Daily trend for this month
./build/tokensaver analytics --by agent               # Recognized agents and unattributed work
./build/tokensaver analytics --by source              # MCP, CLI, Hook, Proxy and Unknown
./build/tokensaver analytics --by filter              # Hook-path savings per filter
./build/tokensaver analytics --by tool --json         # Machine-readable totals
```

You can also ask your agent **“Use tokensaver’s `condense` tool with `op: analytics` to compare this project’s
savings this week with the global totals. Show cache hits and errors too.”**
Restart older servers and reconnect the client to discover the tool.

History starts with the first recorded call. Reports estimate output tokens from
bytes and calls saved from batching. See [how to read the numbers](docs/analytics.md)
for the calculation, privacy settings and historical reports.

## How much does it save?

**Results vary by task, agent, model and baseline.** A long, repetitive log
can shrink substantially. An extra tool call, a retry or a draft that adds
little information can increase token use. These measurements do not
predict a percentage reduction in cost.

### Whole sessions with a prepared prompt

In the [December 29 recording](benchmarks/RESULTS.md#automatic-task-selection),
Codex CLI and Claude Code each ran 12 read-only tasks twice, with the original
question and with evidence from `brief --auto`. Both had their native tools.
Neither used MCP. The test reused questions and baselines during development.
The median describes the middle of the 24 percentage changes. The combined
reduction compares the two token totals, giving larger sessions more weight.
Neither figure measures the effect of simply installing Desktop or MCP.

| Measure | Result |
| --- | --- |
| Total input and output, including cached input | 999,563 → 382,680 tokens, **61.72% fewer** |
| Typical change within this sample | **53.85%** median reduction. 22 sessions used fewer tokens and two used more. |
| Answer checks | 23/24 passed with a draft and 21/24 without. One question failed both ways. |
| Savings with stricter scoring | **55.88%** when only correct, correctly formatted answers earn savings and increases still count |

### What coverage means

**18 of 24** drafts led to a passing answer in the requested format with
fewer tokens. The [workflow plan](benchmarks/WORKFLOW_COVERAGE.md) gives
each category a weight. For example, navigation succeeded once in two tries,
earning 5 of its 10 points. The resulting **59.5% weighted workflow coverage** describes this test plan alone.

Ten of 13 categories had at least one success. They account for **82.0%**
of the planned weight. Bug diagnosis, multi-file changes and infrastructure
had no paired sessions and earned zero points. The weights describe the
benchmark plan. We don't know what share of everyday work TokenSaver covers.

For command support, [53 of 60 tested commands](benchmarks/COVERAGE.md)
have a dedicated or generic filter. Seven pass through as-is. A supported
command can still return its full output when filtering would lose evidence.

### Command output on the current build

The December 31 replay measured only the text returned by tools. Use these
figures when judging command filters separately from prepared prompts.

| Sample | Output tokens before → after (`o200k_base`) | Reduction |
| --- | ---: | ---: |
| [118 mixed cases](benchmarks/SUITE.md#layer-b-holdouts) | 206,295 → 166,025 | **19.52%** |
| 12 separate bug, multi-file and infrastructure cases | 8,657 → 6,054 | **30.07%** |
| [32 particularly repetitive outputs](benchmarks/VERBOSE.md) | 317,627 → 6,525 | **97.95%** |

Of the 118 mixed cases, 26 got shorter, 91 stayed the same length and one
grew in token count. All sampled facts passed in both mixed and separate
cases. Those checks only cover selected details. The verbose set was used
during development and is unusually easy to compress.

**Methodology.** The original [holdout recordings](benchmarks/SUITE.md)
showed 19.88% and 31.85% respectively. The verbose replay also measured
98.07% with `cl100k_base`. A separate [27-command capture](benchmarks/RESULTS.md#hook-path-reduction)
measured 48.9% fewer **bytes**, with nine outputs unchanged.
See the [method](benchmarks/METHOD.md), [formulas](benchmarks/savings.py)
and [replay instructions](docs/development.md#recheck-the-figures).
These figures cannot predict a user's bill or establish accuracy on new tasks.

## Known limitations

- Small reads and native searches can cost less. In six paired OpenCode
  searches, MCP used 64% less input than full reads and 0.54% more than grep.
- A separate historical OpenCode sample with `subq/subq-savant-1.5` reported
  nonzero cost and 42.08% failed MCP calls. It cannot establish current reliability.
- Unsupported formats may pass through unchanged. Condensed views can omit
  context. Follow a suggested page or verify the source before making changes.
- [Historical targets](benchmarks/RELEASE_TARGETS.md) and [open model-dependent
  cases](benchmarks/regressions/README.md) are separate from the
  [v1.0.0 platform checks](docs/verification.md).

## Privacy

The server runs locally. Your agent can send tool results to its provider.
Use a specific project directory. New registrations refuse filesystem roots,
your home and its ancestors, and the system temporary directory itself.
For existing stdio configurations, `serve` warns on stderr and continues.
HTTP profiles include private credentials. Keep them out of source control.

Analytics, cached results and recall data live under `~/.tokensaver`.
Set `TOKENSAVER_ANALYTICS=off` before starting the process to disable recording.
`tokensaver cache clear` clears result entries. `tokensaver recall --clear`
handles stored command output separately. See [data stored on disk](SECURITY.md#data-stored-on-disk).

## Troubleshooting

Run `./build/tokensaver doctor --no-cache --inspect` first: it checks the root,
cache, filters, recall store and a local MCP stdio session. If an agent does
not see the tool, confirm the absolute binary path in its settings, restart
the client and run **Settings → Diagnostics** in Desktop or the per-client commands under
[Connect an agent](#connect-an-agent). If the tray is unavailable or port
8765 is busy, use a stdio profile or `tokensaver start --port 8766` with the
same port in the profile. If analytics shows no calls, check
`TOKENSAVER_ANALYTICS`, restart older servers so the client rediscovers the
tool, and see [docs/analytics.md](docs/analytics.md). Backup copies of changed
client settings live under `tokensaver/backups`. Known client limits are
listed in [docs/compatibility.md](docs/compatibility.md).

## Contributing

Build, test and architecture notes are in [CONTRIBUTING.md](CONTRIBUTING.md)
and [docs/development.md](docs/development.md). The
[original-work policy](CONTRIBUTING.md#original-work) requires writing project
code, regular expressions, filters and fixtures from scratch and using other
projects for ideas and observable behaviour only.
[AGENTS.md](AGENTS.md) repeats that policy for automated contributors.
TokenSaver is licensed under [Apache 2.0](LICENSE). See
[third-party notices](THIRD_PARTY_NOTICES.md) and the bundled texts in `licenses/`.

## Inspiration and credits

[RTK](https://github.com/rtk-ai/rtk) inspired the idea of reducing command
output before it enters an agent’s context. We learned from its CLI
workflow and built TokenSaver so people could use local, open-source tools
from a terminal **or** a desktop window. Desktop lets you choose a folder,
review what an agent can access and see estimated savings. For supported
clients, it can also write the connection settings after you approve them.

TokenSaver runs independently of RTK. We require original
implementations, including regular expressions and examples. See the
[contribution guidelines](CONTRIBUTING.md#original-work) for the policy,
[third-party notices](THIRD_PARTY_NOTICES.md) for dependencies and project
history, and [desktop credits](desktop/NOTICE.md) for fonts and product icons.
