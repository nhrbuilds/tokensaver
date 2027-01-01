# Security Policy

## Supported versions

| Version | Supported |
| --- | --- |
| 0.9.x | yes |
| older | no |

## Scope and design stance

TokenSaver processes local files and stores its analytics locally. Your agent
can send tool results to its provider. The optional [proxy and delegation
commands](docs/reference.md#provider-api-proxy-and-delegation) use configured
upstreams. Review what you share with each client.

- **[`tokensaver ask`](docs/reference.md#review-and-send-one-request)** sends
  the displayed project evidence and task to your chosen CLI after confirmation
  or an explicit `--send ID`. Use `--preview` to stay local. The ID detects
  changes to the draft and settings. Anyone who can regenerate the draft
  can also compute the ID. The child process inherits your environment
  and user permissions. Its temporary working directory and limited tools
  are not a sandbox. Use trusted client binaries and check client retention
  settings. The local credential scan can miss private data.

- **`tokensaver run`** executes the command the agent asked for, with the
  child's own environment, working directory and exit code. It never blocks a
  command. Some analyzers add a report flag (for example `-json` to
  `go test -v`). Output larger than the in-memory budget streams through
  untouched. After the command exits, `run` delivers everything the command
  wrote. It reads a grandchild that holds the pipe until it is silent for 1 s,
  for at most about 5 s, and says when it stops before the pipe closed. Output up to 10 MiB is buffered, so SIGKILL (for example
  `timeout -s KILL`) loses it.
- **`tokensaver hook claude|codex`** reads one hook payload from stdin and may
  rewrite the command to `tokensaver run …`. It exits 0 on every path and
  never issues a permission decision to Claude Code. The Codex and Cursor
  replies need `allow`, so they are sent only for read-only commands that stay
  in the workspace, skip secret files and run no configured program.
- **`tokensaver init`** edits the agent settings file you name. It backs up
  the previous file to `<file>.bak` and touches no other entry.
- **Project filters** in `.tokensaver/filters.toml` are opt-in per directory
  through `tokensaver trust <dir>`, which records the SHA-256 of the file
  content. Changing the file without re-trusting disables it.

## Data stored on disk

- **Recall** (`~/.tokensaver/recall`) keeps the output behind a condensed view.
  Recognized credential shapes are redacted first: secret-named keys,
  Authorization and x-api-key headers, private key blocks, URL passwords and
  known token formats. The matching is heuristic. A secret in any other shape
  is stored as it was printed.
- **MCP result cache** (calls with `cache: true`) stores rendered results,
  including file contents. Shell commands run fresh. If redaction
  would change a result, the cache skips it. The check is heuristic, so do
  not cache secrets. Records written by earlier versions may hold credentials
  until you run `tokensaver cache clear`; expired records stay on disk until
  then.
- **Snapshot and delta indexes** store ordered line hashes and size metadata
  in the private cache. Predictable lines can be guessed from hashes.
  Keep indexes and tags private. Use `--since view` for disk-free rechecks
  or `serve --inspect --no-cache` to disable these indexes. Clear a custom
  cache with `tokensaver cache clear --cache-dir PATH`.
- **CLI raw line rechecks** bypass filters, analyzers and recall. The
  response can include credentials in plain text. Only use this mode with
  trusted local clients and inputs. The index uses zero slots for recognized
  sensitive lines and omits their lengths. Their locations remain visible.
  Detection can miss secrets. The tag verifies only reusable lines. Never
  share the response or rely on the tag to authenticate data.
- Redaction applies to stored copies only. The output printed to the agent is
  not redacted.

## Reporting a vulnerability

Open a private security advisory through GitHub ("Report a vulnerability" on
the Security tab) rather than a public issue. Please include the tokensaver
version, the command or hook payload involved, and the smallest reproduction
you have. You can also reach the maintainer through the repository contact.

Please do not test against third parties or report issues that require a
malicious repository to be trusted by the user; the trust gate is documented
behaviour.
