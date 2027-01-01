# Usage and savings

[Overview](../README.md) · [Connect an agent](agents.md)

TokenSaver records local MCP, CLI, hook and proxy activity. Reports cover
activity recorded since installation or upgrade. They cannot reconstruct earlier
sessions or see calls an agent made through its own tools.

## Desktop

**Overview** and **Activity** always show calls across all folders. They
share agent, method and date filters. Choosing a folder for Tools or One project
leaves both views unchanged. **Usage** offers **This project** once a folder
is chosen. Hover over a tool name for the folder when known.

Today is one local calendar day. The 7-day and 30-day ranges include today.
Long histories group adjacent dates into at most 56 points. Each point uses
the net byte difference before rounding. A gap means calls occurred without
comparable output. An empty day means no calls were recorded.

Select an agent on Overview or use the agent picker. The chart uses all
matching calls. Overview shows the newest five and Activity shows up to 100.
**Unattributed** includes older history, manual CLI calls and unknown clients.
**Unknown** denotes a missing method. Labels come from MCP client information,
a hook adapter or a recognized proxy User-Agent. They are informational.
**Usage** groups the chosen period by tool, agent or method.

MCP settings show configuration. The shared server page shows current
connections, including independent MCP sessions and proxy connections.
Activity counts completed operations. A connection alone generates no savings.

Each forwarded proxy request adds one global call. A successful normalization
compares the decoded tool text before and after that edit. HTTP headers, JSON
escaping, model name changes and unchanged text do not contribute. Failed and
unmodified requests have no savings estimate. No project is inferred from the
proxy process. A tool call and a later proxy request are separate operations.
Only additional reductions made by the proxy are credited to it.

## Terminal

```sh
tokensaver analytics
tokensaver analytics --root /work/shop
tokensaver analytics --by project
tokensaver analytics --by agent
tokensaver analytics --by source
tokensaver analytics --period week --by tool
tokensaver analytics --period week --by impact
tokensaver analytics --period week --by error
tokensaver analytics --period week --by filter
tokensaver analytics --period month --date 2026-11-01 --by day
tokensaver analytics --root . --by week
tokensaver analytics --by month --json
```

The default scope is global. Use the same `--root` used by the server or CLI,
including for `filter` when piping from another directory. A project is the
resolved directory, independent of Git branch, port and client. The project ID
shown with `--root` matches the ID in `--by project`.

The summary covers the current local day, Monday through Sunday, calendar month
and lifetime. These periods overlap. A breakdown defaults to all time and shows
the total first. Use `--period day|week|month|all` to narrow it. The optional
`--date YYYY-MM-DD` selects the calendar period containing that date. All-time
totals always include every recorded date. Days without calls have no detail row.

A `--by filter` breakdown groups CLI runs and MCP shell calls by filter
or analyzer. Older events without a filter label are grouped under `raw`.
The command text itself is never recorded.

Use `--by impact` to see how often an individual result got smaller.
The three savings groups cover positive reductions below 50%, from 50%
up to 90% exclusive, and 90% or more. Each call counts once, even if a
large log dominates the total bytes saved. Unchanged and larger results
have their own rows. Unmeasured calls lack a baseline. Divide the number
of calls in a group by the total **compared** calls for its share of
measured results. Check the errors column too. A failing test can still
produce a much smaller log. This measures output bytes and cannot determine
whether the agent solved the task or how much context the session used.

Use `--by error` to see why calls failed. Each failed call has one fixed
category: `arguments` (refused input, including schema errors and
operations the profile does not offer), `not-found`, `denied` (permissions
or a path outside the project), `budget` (result over the output limits),
`timeout`, `canceled`, `command` (a shell command failed), `protocol` or
`tool`. A few batch input errors, such as too many files or a file without a
path, are still counted as `tool`. Successful calls are `ok`. Failures recorded before categories
existed show as `unknown`. Only the category is stored, never the message,
path or arguments.

The report also counts **repeated calls**: calls whose tool and arguments
match an earlier call in the same MCP session. A repeat is not always wasted,
because files can change in between. Retries after an error and reloads of
unchanged evidence both show up here. Repeated requests that
succeeded and repeated identical failures are counted separately. Only a digest is kept in memory, for at most 4,096
distinct calls per session and 64 sessions on a shared tray server, dropping
the least recently used session first. Stdio and tray sessions never share retry
history, and projects never do. Analytics opt-out does not disable refusal notes
or repeat detection.

The foreground HTTP server (`tokensaver` or `tokensaver start`) is stateless:
its requests carry no session identity. All its clients therefore share one
history until the server stops. A call can count as a repeat, or get the
repeated-failure note, because another client or an earlier conversation sent
it. Follow-up successes can cross clients the same way. The tray likewise keeps
one history per project for direct calls without a session ID, shared by every
client that sends them, for at most 64 projects.

## Ask an agent

The `analytics` operation of `condense` defaults to the MCP connection's project.
Use the following arguments in a tool call.

| Question | Arguments |
| --- | --- |
| How much have we saved in this project? | `{"op":"analytics"}` |
| Which tools contributed this week? | `{"op":"analytics","period":"week","by":"tool"}` |
| How often was the output smaller? | `{"op":"analytics","by":"impact"}` |
| Why did calls fail? | `{"op":"analytics","by":"error"}` |
| How much did the hook path save, per filter? | `{"op":"analytics","period":"week","by":"filter"}` |
| How do daily totals compare this month? | `{"op":"analytics","period":"month","by":"day"}` |
| Which methods saved tokens? | `{"op":"analytics","global":true,"by":"source"}` |
| Which agents used TokenSaver? | `{"op":"analytics","global":true,"by":"agent"}` |
| What are my global totals? | `{"op":"analytics","global":true}` |
| How did we do last November? | `{"op":"analytics","period":"month","date":"2026-11-01"}` |

MCP returns up to 12 detail rows plus totals. Use the CLI for a complete
breakdown. MCP clients can request aggregate usage across projects. Only the
CLI can list project IDs. The `--batch-only` and `--focus` profiles
collect usage but omit the analytics operation. Use the CLI for those reports.

## Interpret the report

- **Calls** counts top-level work requests. A batch is one call. Asking for
  analytics, listing tools and running maintenance commands add no calls.
- **Estimated calls saved** assumes one separate call per file in a successful
  batch or unpaged `select`, including `select --values`. Reading four
  distinct paths together contributes three. An agent could have
  combined those reads itself, so the actual difference is unknown.
- **Hits and misses** count explicit cached file reads. A hit checks the file
  content and reuses the rendering. Directory listings and commands run fresh.
- **Compared** counts calls with a usable full-output baseline. Input and
  output bytes, reduction and estimated tokens use only those calls. They
  include the labels in batch replies and metadata in snapshot replies.
  A fresh `select` uses its exact labeled output as the baseline, so it
  credits no savings for unrequested lines. Rechecks can save bytes.
  Exact settings lookups appear separately as `values`. Their baseline
  counts each distinct source file once, even for multiple fields. A
  targeted native lookup may already be much cheaper than a full read.
  `capture` counts exact field requests without assigning a full-file
  baseline. A native expression can also extract fields directly.
  A single `pack` reply compares original bytes with the complete output,
  including the integrity header. Expansion earns no savings. Multi-page
  replies count as calls and are excluded from comparisons.
  Symbol searches have no reliable baseline. Failed reads are excluded.
  A command with a nonzero exit can still produce a useful log. Commands
  that inject a report format are excluded unless the normal output can be
  reconstructed. Delegation and doctor probes add no estimated savings.
  Older events retain their original measurements, including any inflated
  byte counts. Use a recent date range to evaluate the current version.
- **Estimated tokens saved** is the net difference between original and
  returned bytes divided by four, rounded once per group. Negative values
  mean the result grew. A hypothetical 10,000-byte log reduced to 2,000
  bytes saves about 2,000 output tokens. Tokenizers, languages and code vary.
  Tool definitions, protocol framing, follow-ups, reasoning, provider prompt
  caching and billing are outside this measurement.
- **Errors** includes failed operations. **Time** sums elapsed operation
  duration, which can overlap for concurrent calls. JSON reports microseconds.
- **Repeated calls** counts calls whose tool and arguments match an earlier
  call in the same MCP session. The server compares a digest of the arguments
  only and stores no arguments or content.
- **Repeated calls that succeeded (the earlier outcome may differ)** (JSON
  `repeated_successful_calls`) counts repeated calls whose current call
  succeeded. It says nothing about how the earlier call ended. A repeated
  success is returned unchanged.
- **Repeated identical failures** (JSON `repeated_failed_calls`) counts a
  failed call whose identical earlier call in the session also failed. A
  failure that follows only successes is a repeated request and is not counted
  here. The reply keeps the current message and adds a note chosen from the two
  failure categories:

  | Earlier and current category | The note says |
  | --- | --- |
  | both `arguments`, or both `budget` | change the arguments before resending |
  | the same, any other | the cause may differ, so read the current error |
  | different | act on the current error |
- **Observed follow-up success** (JSON `recovered_calls`) counts a successful
  call that follows a failed call of the same operation, or a rejected
  malformed call, in one MCP session. It is an observed follow-up success, not
  proof that the failure was recovered or that the request was fixed. Each
  failure is followed up at most once.
- **Outcome coverage** (JSON `telemetry_calls`) counts the calls recorded with
  versioned retry telemetry. MCP server and CLI events carry `"v": 2`. A CLI
  call belongs to no MCP session, so it never counts as a repeat or follow-up.
  Events written by earlier versions may have no `v`. When `telemetry_calls` is
  below `calls`, the outcome split and follow-up successes of the other calls
  are unknown, so those three counts are incomplete. A zero does not mean that
  none happened. The text reports then say for how many calls the split is
  known. Benchmark records leave the three fields out (see
  [retry telemetry](../benchmarks/METHOD.md#retry-telemetry-contract-v2)).
- **Failure categories** (`--by error`) record one fixed label per failed
  call and never message text: `arguments` (invalid operation, missing or
  unsupported argument, invalid selector, wrong field name, invalid
  combination, unsupported context size, unsupported language, schema
  rejection), `not-found` (missing file or record), `denied` (permission or
  a path outside the project), `budget` (result over the output limits),
  `timeout`, `canceled`, `command` (a shell command failed or was cut),
  `protocol` and `tool` (any other error).

## Effectiveness report

`tokensaver analytics --effectiveness [--period day|week|month|all] [--json]`
prints measured counts beside byte-derived estimates for one scope and period
(default: the last 7 days; `--root DIR` limits it to one project).

- Measured: tool calls, comparable calls, successful, failed, repeated,
  repeated calls that succeeded, repeated identical failures and observed
  follow-up successes. `telemetry_calls` shows how many calls the last three
  outcome figures cover.
- Estimated from comparable calls only: original, returned and saved output
  tokens (bytes / 4), the output reduction, and the share of calls with
  positive savings, 90% or more savings and negative savings.
- Whole-session savings are unavailable without client usage data. Tool
  definitions, prompts, cached or uncached input, reasoning tokens, failed
  attempts and billing are not measured, and the estimates are not provider
  billing data.

## Local storage and privacy

Usage is appended to private daily files under `~/.tokensaver/analytics/`.
Records contain a method, a hashed project ID where available, a recognized product label when available,
tool name, sizes, duration and status fields. They omit commands, arguments, full paths, source text and responses.
While recording is enabled, TokenSaver also saves the final directory name
for each new project in a separate private file under
`~/.tokensaver/analytics/labels/`. These filenames use the project ID.
Delete that directory to clear the saved names. A later recorded call can
recreate a name. Desktop also uses recent folders and existing local server
registrations to match older IDs. These labels and paths stay out of the
daily events and CLI and MCP analytics reports.

No usage is uploaded by tokensaver. An agent can send the report it requests
to its model provider.

Set `TOKENSAVER_ANALYTICS=off` in the process environment before starting
tokensaver to disable recording and hide the analytics MCP tool. Restart any
running tray or server for the change to apply. Existing history remains
available from the terminal. History is separate from the result cache and
persists until you remove its daily files. The `--quiet` flag suppresses byte
logs and leaves local analytics enabled.
