# Benchmarks

See the [verbose suite and release criteria](METHOD.md) for tool-output token
counts across builds, tests, logs and diffs. The live studies below used
different tasks. Their percentages cannot be combined with the replay scores.

## Read-only comparison with smaller native clients

How much does a prepared answer help if the native client already has a
short system prompt? The [offline comparison](reader_audit.py) pairs
36 previously recorded questions by task, client and fixture. Native
clients could inspect the files. Prepared readers received a draft and
had no tools. Both used low effort. Counts include output and cache reads.

| Client | Native tokens | Prepared tokens | Reduction | Excluding cache reads | Passed native / prepared | Passed and saved at least 90% |
|---|---:|---:|---:|---:|---:|---:|
| Codex Luna | 384,790 | 109,151 | 71.63% | 37.30% | 16 / 14 | 0/18 |
| Claude Sonnet | 267,642 | 27,580 | 89.70% | 71.56% | 16 / 16 | 9/18 |
| Combined | 652,432 | 136,731 | **79.04%** | **51.30%** | 32 / 30 | 9/36 |

All 36 prepared runs used fewer total tokens. The median reduction was
83.34%. **30 passed and saved tokens**, including 28 where the native
answer also passed. Removing cached reads gives 237,400 → 115,611 tokens
and 23 cheaper passing answers. These are token counts, independent of pricing.

**Four answers regressed.** Luna missed both [successive-call
checks](#live-answer-checks) and the [migration inventory](#live-migration-inventory). Sonnet missed a [deployment log
check](#one-deployment-log-in-four-clients). Retain access to the source
for stateful code and use explicit exclusions only for known routine log
lines. A separate filtered log run passed. The original results remain
in this table. Charging an extra native attempt for all six failed
prepared answers would bring usage to 274,082 tokens, down 57.99%.
This assumes perfect detection and does not guarantee a successful retry.

Reproduce with `python3 -B benchmarks/reader_audit.py`. The sample includes
the ten [calibration controls](standalone-native.json) with their published
revised standalone answers plus the original reader arms for caller and
paired lookups, repeating records, patches, settings, packing, source
selection, deployment logs and the migration inventory. It excludes retries, alternate encoders,
grouped questions, edits and MCP arms. Kiro credit records have no
comparable whole-session token total. The runs span several revisions
and include manually selected evidence. They overlap other studies here.
They measure selected questions and cannot estimate daily task coverage
or the effect of installing MCP.

### Reviewed terminal output

We revisited the four tasks with a lost native pass in the 36-pair study.
Both Codex Luna and Claude Sonnet ran each question once at low effort with
[`ask --evidence-stdin`](../docs/reference.md#ask-about-terminal-output).
These [eight follow-ups](evidence-sessions.json) reuse the earlier native
controls and exact answer checks. They do not replace the original runs.

| Question | Client | Native | Earlier reader | Piped evidence |
|---|---|---:|---:|---:|
| Go seek and partial read | Luna | 13,635 pass | 5,840 fail | 5,670 fail |
| Go seek and partial read | Sonnet | 13,220 fail | 1,520 fail | 1,301 pass |
| Python insertion and search | Luna | 13,402 pass | 6,027 fail | 5,665 pass |
| Python insertion and search | Sonnet | 12,714 pass | 1,775 pass | 1,323 pass |
| Migration inventory | Luna | 50,284 pass | 5,665 fail | 5,685 pass |
| Migration inventory | Sonnet | 11,193 pass | 1,061 pass | 1,105 pass |
| Deployment log | Luna | 16,704 fail | 7,119 pass | 5,735 pass |
| Deployment log | Sonnet | 18,524 pass | 2,913 fail | 1,690 pass |

The new reader passed **7/8** checks, including five of the six native
passes. Totals fell from 149,676 to 28,174 tokens (**81.18%**) including
cache reads. Median reduction was 89.14%. Three passing runs saved at
least 90%. Excluding cached reads gives 53,296 → 23,950 (**55.06%**)
and no 90% reductions. These counts include output and the failed answer.

The [runner](evidence_sessions.py) supplies two local execution traces,
the `locate --summary` inventory and the deployment log with
[known routine lines excluded](#one-deployment-log-in-four-clients).
The probes exercise the installed standard libraries. We wrote them for
these questions. The earlier readers saw source excerpts or packed logs
and lacked these observations. The inventory already used a summary.
Evidence preparation takes work. Prior knowledge of the tasks and model
variation limit the comparison. These results cannot predict how often
an agent would choose the right evidence or how much it saves overall.

Luna still missed the exact Go answer with the execution trace. Separately,
the offline check extracts fields directly using `select --capture` over
both CLI and stdio MCP. Both traces matched the original graders after
local formatting. This requires patterns for the known output formats.
No model calls or estimated session savings are attributed to those checks.

Run `python3 -B benchmarks/evidence_sessions.py` for the recorded totals.
Add `--binary ./build/tokensaver` to run the probes, verify extraction and check
the eight previews locally with the [pinned libraries](#live-answer-checks).
Adding `--run` to that command sends eight requests and may consume quota.

## Settings lookups

### Exact values and comparisons

The [stdio replay](values_replay.py) asked for one known scalar per file
with `op=select` and `name=values`. It uses the same installed packages,
field choices and accounting as [the brief replay](#known-paths-over-stdio-mcp).
Independent parsers checked each returned value and its type. Counts include
arguments and text in `o200k_base`, excluding schemas, transport and model
turns. The baseline reads complete files with `cat`. A targeted native
lookup can cost much less. We charge a full read plus the error for each
refusal without sending refused content to a model.

| [Sample](values-replay.json) | Verified | Full read | Exact lookup | Reduction | At least 90% |
|---|---:|---:|---:|---:|---:|
| npm package JSON | 120/120 | 60,577 | 3,268 | 94.61% | 106 |
| Cargo TOML | 118/120 | 126,753 | 10,716 | 91.55% | 106 |
| CI workflow YAML | 120/120 | 95,542 | 4,173 | 95.63% | 52 |
| Total | 358/360 | 282,872 | 18,157 | **93.58%** | 264 |

354 requests were smaller. Two TOML files triggered the sensitive-content
filter. Exact lookups used 19.58% fewer tokens than `brief` on this sample.
Counting output alone gives 281,672 → 9,999 tokens (96.45% less).

Grouping the same files by sample position into synthetic triples, one
of each format, gave 282,632 → 17,440 tokens (93.83% less). We verified
all 354 values in 118 successful groups. Two groups were refused.
115 of 120 groups saved at least 90%. These are known-path lookups across
unrelated files. They do not measure project coverage or session savings.

To rerun, adjust the three public package roots to local paths.

```sh
python3 -B benchmarks/values_replay.py --binary ./build/tokensaver \
  --json /usr/lib/node_modules/npm --toml ~/.cargo/registry/src/index.crates.io-* \
  --yaml "$(go env GOMODCACHE)"
```

### Live release comparison

Two clients each checked seven fields in the same synthetic JSON, TOML,
YAML and INI files. An exact answer had to report three versions in order
and flag only the staging mismatch. The [session records](values-sessions.json)
include output and cached input. Each cell represents one low-effort run.

| Mode | Codex Luna | Claude Sonnet |
|---|---:|---:|
| Native tools | 20,911 fail | 10,221 pass |
| MCP values in order | 17,638 fail | 3,934 pass |
| Automatic draft | 5,848 fail | 1,533 pass |
| Native tools, clearer format | 20,550 fail | 10,259 pass |
| MCP with explicit comparisons | 17,728 pass | 4,143 pass |
| Reviewed `ask --values` with comparisons | 5,707 pass | 1,148 pass |

For the last three rows, native usage totaled 30,809 tokens. The MCP
comparison used 21,871 (29.01% less) and the reviewed draft used 6,855
(77.75% less). Excluding cache reads gives 6,985 native, 7,303 with MCP
(4.55% more) and 6,855 reviewed (1.86% less). Pricing varies. Prompts
differ, one native control failed, and a single fixture cannot establish
accuracy or savings on other work.

Two diagnostic runs are stored separately. Luna received all seven values
but flagged a matching pair and missed the format (17,623 tokens). Sonnet
passed after two failed requests with a redundant root path (9,922 tokens).
The revised tool accepts the configured root. Both final comparison calls
succeeded on the first attempt.

`python3 -B benchmarks/values_sessions.py --binary ./build/tokensaver` checks
the fixtures locally. Adding `--run` submits twelve requests to the
installed clients and can consume subscription allowance.

### Known paths over stdio MCP

The [offline replay](manifest_replay.py) sent one explicit scalar path per
file to `condense` with `op=brief`. The baseline is a `cat` command and
the entire file. The prepared count includes compact JSON arguments and
returned text. Both use `o200k_base` and exclude transport, tool schemas
and model turns. A refused call pays for the failed lookup **and** the
full read in this comparison. No refused content went to a model.
A native targeted query such as `jq` may already be cheaper.

| [Local corpus](manifest-replay.json) | Verified | Full read | Prepared | Reduction | Median | At least 90% |
|---|---:|---:|---:|---:|---:|---:|
| npm package JSON | 120/120 | 60,577 | 3,595 | 94.07% | 93.68% | 97 |
| Cargo TOML | 118/120 | 126,753 | 13,171 | 89.61% | 91.24% | 75 |
| CI workflow YAML | 120/120 | 95,542 | 5,811 | 93.92% | 82.65% | 36 |
| Total | 358/360 | 282,872 | 22,577 | **92.02%** | — | 208 |

352 lookups were smaller. Two TOML inputs triggered the sensitive-content
filter. Independent parsers checked JSON types and values, TOML source
lines and reparsed values, and YAML source lines covering the requested
scalar. The sample uses the first 120 distinct files by SHA-256 per
format up to 512 KiB. The digest modulo eligible leaf count selects the
field. TOML skips indexed paths so excerpts can be independently reparsed.
YAML uses nonempty scalars. The [records](manifest-replay.json) include
corpus fingerprints. Different installed packages change the sample.

### One cross-file question in two clients

Both clients and both arms returned the three exact versions in order on
[a synthetic project](settings_sessions.py) containing similar development
and production values. Native clients could look up the values themselves.
The prepared arm used `ask` with a self-contained preview and no lookup
tools. The same question supplied the paths to both arms. The
[session records](settings-sessions.json) count input and output at low effort.

| Client | Native | Prepared | Reduction | Native excluding cache reads | Prepared excluding cache reads |
|---|---:|---:|---:|---:|---:|
| Codex Luna | 13,895 | 5,659 | 59.27% | 2,937 | 5,659 |
| Claude Sonnet | 13,489 | 1,085 | 91.96% | 3,735 | 1,085 |

Together the two pairs used 75.37% fewer tokens including cache reads.
Excluding them, the total **increased 1.08%**, from 6,672 to 6,744.
This small pilot cannot establish typical savings, a billing reduction
or general accuracy. Cache reads and writes can have different prices.

Reproduce with Python 3.11+ and [benchmark dependencies](requirements.txt).
Use public installed package roots. Only the last two commands send
synthetic tasks to signed-in clients and consume quota.

```sh
python3 -B benchmarks/manifest_replay.py --binary ./build/tokensaver --json /usr/lib/node_modules/npm --toml ~/.cargo/registry/src/index.crates.io-* --yaml "$(go env GOMODCACHE)"
python3 -B benchmarks/settings_sessions.py --binary ./build/tokensaver
python3 -B benchmarks/settings_sessions.py --binary ./build/tokensaver --run codex
python3 -B benchmarks/settings_sessions.py --binary ./build/tokensaver --run claude
```

## Saved Git patches

**Use this when you have a large saved patch and a specific question.**
If the checkout is available, Git can already show a complete change to
one file more cheaply. Reading the whole patch once also costs less than
requesting every change separately in this study.

### File and hunk selection

The [offline replay](diff_replay.py) considers all 942 changed paths across
59 consecutive first-parent comparisons ending at `3156439`. Each query
starts with a fresh saved patch. Git generates each file's reference
bytes independently with rename detection disabled. Concatenating them
must reproduce the full patch. The runner verifies labels and every
returned byte after reassembling MCP pages. A second pass picks the middle
identifier of at least four ASCII characters from added and removed lines,
then independently selects the matching hunks. Two files have no such
identifier. This is an evidence test on project history with known paths.

| Request | Exact | One call and exact | Savings vs fresh full patch | At least 90% saved | Savings vs path-specific Git |
| --- | ---: | ---: | ---: | ---: | ---: |
| Full file change | 927/942 | 806 | 96.30% | 749/942 | −5.12% |
| Hunks containing a literal | 925/940 | 808 | 96.39% | 772/940 | 42 extra tokens in total |

Both passes refused 15 sensitive changes. No returned selection differed
from the reference. On the 270 multi-hunk cases the hunk query saved
24.35% against the file-specific Git output and was smaller in 187 cases.
Single-hunk files offer little scope for removing unrelated changes.

[Counts](diff-replay.json) use `o200k_base` on MCP arguments and text
including continuations. Cursor digests are normalized to a fixed ID.
The two baselines count either the full patch plus read arguments, or just
the targeted Git output. On refusal or mismatch we charge the attempted
call plus the appropriate baseline. This is an accounting penalty. No
refused content goes to a provider. Reading every patch once would use
1,095,468 tokens. Charging a fresh full read for every path uses 54,452,062.
These are separate lookup costs, excluding model replies and setup.

### One review question in two clients

In a [synthetic 52-file patch](diff_sessions.py) both clients returned
all six requested old and new values correctly in both arms. Native clients
had read-only tools and the two target paths. Prepared clients received
the same paths as patch fragments in a reviewed `ask` prompt without tools.
The [recorded sessions](diff-sessions.json) use low effort and count
input, cache reads and output. Prompt instructions and tool availability
also changed. These single pairs cannot establish general accuracy.

| Client | Native | Prepared | Whole-session savings |
| --- | ---: | ---: | ---: |
| Codex Luna | 17,210 | 5,800 | 66.30% |
| Claude Code Sonnet | 21,039 | 1,264 | 93.99% |
| Combined | 38,249 | 7,064 | 81.53% |
| Excluding cache reads | 22,648 | 7,064 | 68.81% |

Both commands below are offline. The first needs the full Git history.
Adding `--run codex` or `--run claude` to the second spends quota on two
sessions in disposable synthetic projects.

```sh
python3 -B benchmarks/diff_replay.py --binary ./build/tokensaver
python3 -B benchmarks/diff_sessions.py --binary ./build/tokensaver
```

## Edits in large files

[`--within`](../docs/reference.md#limit-edits-to-named-functions) prepares
a proposed change when the user knows the target files and function names.
The two measurements below answer different questions.

### How often did the preview include exactly the requested functions?

The [offline replay](function_selection.py) uses the same 400 file pairs as
[the paired source study](paired_files.py). It compares each numbered line
and range to independent Go and Python syntax trees, including same-named
declarations in either target. The first pass included extra comment lines
after the last statement in three Python functions. After narrowing those
ranges, **399 of 400** previews matched. One sensitive-content refusal
remained. Failures cost the attempted preview or error plus the full input.
No rejected content went to a provider.

| Source | Exact pairs | Full files and task | Preview and fallback | Saved | Median | At least 90% saved |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| TokenSaver Go | 200/200 | 962,759 | 179,903 | 81.31% | 80.04% | 23/200 |
| Python standard library | 199/200 | 6,115,290 | 160,322 | 97.38% | 97.50% | 190/200 |

[Recorded counts](function-selection.json) use `o200k_base` on local Codex
previews, excluding client instructions and replies. Larger Python files
drive the **95.19% aggregate**. Only **213 of 400** pairs saved 90% or
more. A precise native lookup could use less than a full read. This
measures source selection, without evaluating any model's repair.

### Did the proposed changes work?

We expanded four existing two-file repairs with 60 unrelated functions
before and 60 after each target. Each project failed its initial check.
All four full-file requests exceeded the default preview budget. With
higher limits the full patch prompts used 21,511 tokens versus 1,540 for
the revised previews, **92.84% fewer**. All four reference diffs applied,
preserved surrounding bytes and passed their isolated behavior checks.

The [live comparison](function-edits.json) uses the same synthetic projects
and task wording for both arms at low effort. Native clients edited files
with tools. The prepared client received a reviewed prompt without tools.
The runner checked and applied the diff only in a disposable project.
Checks include the project file list, unchanged surrounding bytes and
behavior in an isolated Linux runtime. Verification ran outside the
sessions. Counts include input, cache reads and output.

| Task | Client | Native | Initial proposal | Revised proposal | Revised savings |
| --- | --- | ---: | ---: | ---: | ---: |
| Shipping threshold, Python | Luna | 35,526 | 5,963 | 6,038 | 83.00% |
| Retry delay, JavaScript | Sonnet | 29,007 | 1,761 failed | 1,658 | 94.28% |
| Labels, Python | Sonnet | 25,720 | 1,666 | 1,697 | 93.40% |
| Pagination, PHP | Luna | 33,592 | 5,975 | 6,045 | 82.00% |
| Total | Both | 123,845 | 15,365 | 15,438 | 87.53% |

The initial JavaScript attempt produced no applicable diff. A repeat
used another 1,784 tokens and applied but failed the behavior check.
The first preview omitted the default and import. We added short read-only
headers and clarified the range instructions, then reran all four
proposals against the original controls. All four native and all four
revised edits passed. We did not isolate which change helped. Excluding
cache reads, the revised comparison was **41,834 → 15,438**, down **63.10%**.
Counting all nine development proposals against the four controls gives
**32,587** tokens, down **73.69%**. These are tuned examples with known
functions. They do not establish general reliability or automatic MCP savings.

Reproduce the offline checks locally with the benchmark dependencies,
Linux Bubblewrap, Node, PHP and Python. Adding `--run codex` or
`--run claude` to the second command starts four metered sessions with
the selected client, including native edits in temporary projects.

```sh
python3 -B benchmarks/function_selection.py --binary ./build/tokensaver
python3 -B benchmarks/function_edits.py --binary ./build/tokensaver
```

## Explicit exclusions

Use [`select --exclude` or MCP `except`](../docs/reference.md#exclude-known-routine-lines)
when you know the routine output format. The question here is which lines
remain after removing those exact patterns. We used one expression for all
12 log captures and one for all 12 test reports in the verbose suite. They
match routine successful invoice messages, test start lines and passing
test records. Go test uses the reconstructed console text. This is a
development replay on known formats. Compiler messages, diffs and unrelated
workflows aren't covered by these two queries.

The [runner](except_replay.py) verifies every returned line, line number and
omission count against an independent full-line match. It compares the
selected lines with `rg --no-config -nvx` for the same expression.
All 24 reports kept the expected lines, including failures. Each needed
one MCP call. The [recorded counts](except-replay.json) use `o200k_base`.

| Comparison | Baseline | Returned | Reduction | Smaller |
| --- | ---: | ---: | ---: | ---: |
| CLI output vs full text | 196,297 | 2,936 | 98.50% | 24/24 |
| MCP output vs full text | 196,297 | 2,260 | 98.85% | 24/24 |
| MCP arguments and output vs cat | 196,417 | 3,244 | 98.35% | 24/24 |
| MCP arguments and output vs inverted rg | 2,986 | 3,244 | −8.64% | 8/24 |

MCP avoids repeating the expression from the request and shortens labels
on isolated lines. Including the expression as in the CLI cost 3,920 tokens
with arguments. An agent already using a precise inverted search may spend
less by keeping it. The replay excludes setup, reasoning and follow-up calls.

### One deployment log in four clients

The [live study](record-sessions.json) asked for two values and every
exception in a 200-line synthetic log. We graded the six requested fields,
including order and zero padding, with exact string equality. The pack arms
kept the two requested uploads literal. After the first comparison, we
provided a known pattern for routine records to `except` and reran the
inspection. A final repeat used the shorter MCP labels. These 24 sessions
cover **one task**. They reuse the same native controls.

The native arms could use read-only project tools. The MCP arms also had
a specific suggested call and could check the source. The reader received
a prepared CLI result with no inspection tools. Codex Luna and Claude
Sonnet used the lean standalone study settings at low effort. Their counts
include cached input. Kiro Kimi K3 and Grok 4.7 report **credits**. An ×
marks a failed answer. Failed sessions count in full.

| Mode | Luna tokens | Sonnet tokens | Kimi credits | Grok credits |
| --- | ---: | ---: | ---: | ---: |
| Native | 16,704 × | 18,524 | 1.2356 × | 0.7045 |
| MCP pack | 65,084 | 10,682 | 1.7663 × | 1.4416 |
| Reader with pack | 7,119 | 2,913 × | 1.0125 | 0.5332 |
| MCP except, original labels | 19,772 | 9,151 | 0.9990 × | 0.7891 × |
| Reader with explicit exclusions | 5,707 | 1,458 | 0.9138 | 0.6127 |
| MCP except, shorter labels | 19,687 | 9,233 | 1.2779 × | 0.7975 |

- **The filtered reader passed all four checks.** Luna and Sonnet together
  used 7,165 vs 35,228 tokens, down 79.66% including cache reads and
  84.71% excluding them. Only Sonnet saved at least 90%.
- **MCP savings varied.** Luna made six pack calls with one tool error.
  Grok made nine. The last MCP run returned 525 bytes from 17,021 in one
  call for each client. Luna and Sonnet together saved 17.91% or 38.11%
  excluding cache reads. Luna used 17.86% more tokens than native.
  Both Kiro models spent more credits than native on that last run.
- **Quality varied too.** Sonnet lost a passing answer with the packed
  reader. Grok lost a native pass on the first MCP exclusion run and passed
  the repeat. Kimi returned seven fields in the last run, with the first
  three correct. The runs cannot establish what caused those differences.
  The CLI and MCP choices remain explicit. Verify answers using the source.

```sh
python3 -B benchmarks/except_replay.py --binary ./build/tokensaver
python3 -B benchmarks/record_sessions.py --binary ./build/tokensaver
```

The offline checks require the benchmark Python dependencies and ripgrep.
To run paid sessions on synthetic files, add `--run codex`, `--run claude`,
`--run kimi-k3` or `--run grok-4.7` to the second command. Each runs five
sessions with the current build. Use `--mode except-mcp` for just that
request. The initial long MCP labels are historical.

## Opt-in command packing

The [production replay](run_packing.py) compares the same 27 console captures
as the [default hook path](#hook-path-reduction). Every case goes through
both renderers, with the same command, capture, exit status and working recall.
The [current counts](run-packing-v3.json) and [prior counts](run-packing.json) include recall hints and exit lines.
Counts use `o200k_base` with a fixed 12-character ID replacing each randomly
generated recall ID. The Go test input is reconstructed verbose console text.

| Mode | Raw tokens | Returned | Reduction | Median | Smaller | ≥90% saved |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Default `run` | 153,059 | 80,587 | 47.35% | 11.55% | 17/27 | 4/27 |
| Prior `TOKENSAVER_RUN=pack` | 153,059 | 25,799 | 83.14% | 80.08% | 26/27 | 10/27 |
| Current `TOKENSAVER_RUN=pack` | 153,059 | 20,281 | 86.75% | 90.29% | 26/27 | 14/27 |

The current opt-in path used 74.83% fewer output tokens than the default
renderer. Fifteen captures improved and twelve stayed identical after
normalizing recall IDs. Only the short Git status remained raw.

Compared with the prior opt-in version, four results shrank and 23
stayed the same. These changes came from representing repeated numeric
columns as independent cycles. The Cargo build fell from 2,121 to 231
tokens, the directory listing from 1,812 to 156, the process list from
1,108 to 318 and the Kubernetes listing from 1,340 to 158.
Outputs with many unrelated IDs remain expensive. The service status
still consumed 2,774 of its original 3,593 tokens.

For every newly packed output, a separate Python decoder checked every
reconstructed line and the runner compared the SHA-256 of the recalled
bytes with the original. The Go encoder independently requires byte equality.
Other cases retain their usual reductions or passthrough behavior. The
captures were used during development. **26/27 measures smaller outputs
in this set.** It cannot establish workflow coverage, model accuracy or
whole-session savings. Exact reconstruction also does not guarantee a model
will interpret a counter correctly. Check individual records with recall.

```sh
review=$(mktemp -d)
go build -o "$review/replay" ./benchmarks/replay
python3 -B benchmarks/run_packing.py --binary "$review/replay"
```

### Experimental templates

The opt-in `TOKENSAVER_RUN=templates` mode offers extra representations
for repeated file reports, tables with counters and repetitive Git logs.
It keeps the regular and `pack` modes available. The [new replay](run-templates.json)
uses the same captures, commands, token accounting, exit checks and recall
verification as above. A [separate decoder](console_decode.py) expanded
every new template to the original lines.

| Rendering | Tokens returned | Reduction vs raw | Median | Smaller | ≥90% saved |
|---|---:|---:|---:|---:|---:|
| Raw | 153,059 | — | — | — | — |
| Default | 80,587 | 47.35% | 11.55% | 17/27 | 4/27 |
| Pack | 20,281 | 86.75% | 90.29% | 26/27 | 14/27 |
| Templates | 14,625 | 90.44% | 93.38% | 26/27 | 16/27 |

Six returned fewer tokens than pack. ESLint went from 4,803 to 1,673,
TypeScript from 636 to 212, Git history from 1,630 to 892, the filesystem
listing from 1,279 to 661, the container list from 832 to 486 and rsync
from 1,475 to 1,075. The other 21 counts stayed the same. These captures
informed development. The measured reduction is specific to console
output and excludes client context, instructions and follow-up calls.

### Console template accuracy

One [synthetic question](console_sessions.py) required eight exact fields
from TypeScript, ESLint, worker inventory and Git history. Both clients
received each version of the evidence directly with the standalone reader,
no tools and low effort. Codex ran templates first and Claude ran raw first.
The table includes all [recorded attempts](console-sessions.json), counting
input plus output. There were no reported cache reads. A pass requires
the complete exact answer.

| Evidence | Luna tokens | Correct fields | Sonnet tokens | Correct fields |
|---|---:|---:|---:|---:|
| Raw | 17,032 | 7/8 | 16,809 | 8/8 |
| Default | 9,115 | 7/8 | 6,460 | 8/8 |
| Templates | 7,051 | 0/8 | 3,620 | 8/8 |
| Selected recall lines | 5,950 | 0/8 | 1,680 | 8/8 |
| Separate structured review | 6,633 | 7/8 | — | — |

**Do not rely on templates for exact answers without verification.**
Luna missed the lint identifier with raw and default output, and did
not return eight fields with templates or recall. Sonnet passed every
check on this one task. The recall trial used manually chosen search
patterns and the new header flag to supply exact rows directly. It
does not include a previous model turn or the cost of selecting searches.
The final Luna trial changed to eight questions at medium effort and
required supporting quotes. It missed the commit prefix. Quote validation
alone cannot establish that an answer is correct. The sample cannot
estimate general accuracy, whole-session savings or coverage.

To reproduce the console totals and verify the prompts locally on Linux,
run the commands below. Add `--run codex` or `--run claude` to a
`console_sessions.py` command to spend quota. Only Codex supports the
structured review. The recall test uses temporary synthetic commands.

```sh
review=$(mktemp -d)
go build -o "$review/replay" ./benchmarks/replay
go build -o "$review/tokensaver" ./cmd/tokensaver
python3 -B benchmarks/run_packing.py --templates --binary "$review/replay"
python3 -B benchmarks/console_sessions.py --binary "$review/replay"
python3 -B benchmarks/console_sessions.py --recall-cli "$review/tokensaver"
python3 -B benchmarks/console_sessions.py --review-cli "$review/tokensaver"
```

## Numbered log lookups with cycles

We tested two new [synthetic log tasks](cycle_sessions.py) with read-only
Codex Luna and Claude Code Sonnet sessions at low effort. The queue task
asks for three fields from one event plus a lost lease and source location.
The rollout task asks for data from a two-line worker record and a warning.
Both previously exceeded the default automatic draft budget. The updated
draft keeps each requested record and diagnostic visible. Its compact
background rows still expand to the full log.

Each native session had project inspection tools. The prepared arm used
`ask` without tools. Both got the same question. An exact match requires
all fields in order, including leading zeroes. All four pairs passed.
No pair saved 90%. Token totals include cached input unless indicated.

| Client | Native | Prepared | Saved | Native excluding cache | Prepared excluding cache | Saved excluding cache |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Codex Luna | 60,636 | 12,495 | 79.39% | 14,623 | 12,495 | 14.55% |
| Claude Sonnet | 25,758 | 3,805 | 85.23% | 2,942 | 3,805 | −29.33% |
| Combined | 86,394 | 16,300 | **81.13%** | 17,565 | 16,300 | **7.20%** |

The [ten recorded sessions](cycle-sessions.json) include two earlier
rollout drafts. Their two-line templates could start with the indented
detail of the preceding worker. Expansion was exact but the pairing was
hard to follow. The final renderer avoids that layout. We repeated both
prepared rollout requests and reused the other six results. The initial
prepared total was 16,272 and all four answers also passed. This experiment
measures two numbered lookups on periodic data. It cannot establish general
agent coverage, savings on arbitrary logs or cost savings.

```sh
python3 -B benchmarks/cycle_sessions.py
python3 -B benchmarks/cycle_sessions.py --binary ./build/tokensaver
```

Both commands stay local. The second verifies fixtures and checks that the
requested lines remain literal in the previews. Adding `--run codex` or
`--run claude` to it sends four metered requests for that client.

## Codex review with excerpts

`ask codex --review-json` sends up to eight short questions in a single
reviewed prompt. One request shares startup overhead. Codex returns
numbered fields and short quotes. TokenSaver matches each quote against
the draft sections assigned to that question. The CLI shows the excerpts
beside each answer so you can check the reasoning.

### Eight questions per request

We combined the six workflow groups below into three projects with two
subdirectories each. Both arms used the same scoped paths. For both
TypeScript questions we asked for the value returned **for the explicit
status**, removing ambiguity about “fallback”. All 24 original graders
were unchanged. These are reused synthetic tasks, not independent validation.

Codex Luna ran at medium effort. Native Codex had read-only tools and
received the questions. The prepared client received selected evidence
and no inspection tools. Both ran once per project, alternating which
went first. Grading used only the answers. Totals include input, cache
reads and output.

| Project | Native tokens | Prepared tokens | Saved | Correct native / prepared |
| --- | ---: | ---: | ---: | ---: |
| 1 | 50,016 | 7,406 | 85.19% | 5/8 · 8/8 |
| 2 | 68,659 | 7,379 | 89.25% | 8/8 · 8/8 |
| 3 | 82,762 | 7,362 | 91.10% | 8/8 · 8/8 |
| Total | 201,437 | 22,147 | **89.01%** | 21/24 · 24/24 |
| Excluding cache reads | 56,814 | 22,147 | **61.02%** | Same sessions |

One of three groups reached 90%. This measures the combined effect of
prompt preparation, client settings and tool availability. It cannot
predict billing, MCP savings or coverage across ordinary agent work.

### Smaller batches and failed attempts

We also used the seven [earlier native controls](#rejected-grouped-answer-experiment)
with the original questions. Native Codex got 27/30 using 242,645 tokens.
Each row below repeats those groups with a different prepared format.
A lost pass means the native answer passed and the prepared answer failed.

| Format | Tokens | Saved | Correct | Lost passes |
| --- | ---: | ---: | ---: | ---: |
| Numbered answer fields | 44,025 | 81.86% | 28/30 | 2 |
| One exact quote per answer | 45,927 | 81.07% | 23/30 | 7 |
| Multiple excerpts per answer | 45,566 | 81.22% | 29/30 | 1 |

The single-quote version withheld the checkout group and received zero
credit for all six questions. Multiple excerpts recovered that group.
Six of seven groups then passed every check and cost fewer tokens.
None reached 90%. Excluding cache reads the reduction was 35.84%.
The remaining miss asked for a TypeScript status and “fallback” string.
The rubric requires the return value on the matching branch. The evidence
check passed despite the wrong answer. Keep the original score separate
from the reworded comparison above.

[Recorded data](review-groups.json) contains counts and grades without
model answers or source text. Both multiple-excerpt trials used the same
prompts and quote checks as the review command. The initial local output
adapter exposed answers alone. The shipped review format also displays
the quotes. We verified identical prepared prompts offline and checked
the final output on a separate two-question Go example.

```sh
python3 -B benchmarks/review_groups.py
python3 -B benchmarks/review_groups.py --binary ./build/tokensaver
```

Both commands stay offline. The second also checks the final prompt
digests and fixture identities. Adding `--run` uses the current Codex
login for seven prepared requests and three new pairs. The two discarded
formats remain recorded only.

## Rejected grouped answer experiment

We ran seven paired groups per client, covering the 24 questions in ten
[workflow families](METHOD.md#paired-opencode-study) and six questions in
one checkout project. Both arms got the same groups, order and JSON format.
Native clients had the lean read-only setup. Prepared clients got a reviewed
`brief --auto --answers-json` with experimental standalone instructions and
no inspection tools. This is a separate study from the MCP release gate.

| Client | Native tokens | Prepared tokens | Reduction | Correct native / prepared | Lost native passes |
| --- | ---: | ---: | ---: | ---: | ---: |
| Codex Luna, medium | 242,645 | 43,558 | 82.05% | 27/30 · 27/30 | 3 |
| Claude Sonnet, low | 247,441 | 13,215 | 94.66% | 24/30 · 25/30 | 5 |

The initial run saved **88.42%** in total or **82.57%** excluding cache
reads. Nine of 14 prepared groups were cheaper and passed every check.
**Eight answers regressed**, so this mode stays in the benchmark. The
Codex totals obscure three lost answers offset by three improvements.
All three incorrect Codex groups passed JSON validation. Sonnet returned
an invalid array in one prepared group and one native group. Each such
group received zero credit. A valid array is only a format check.

Revised instructions reused the native controls. Sonnet reached 29/30
with one unresolved diagnostic. Luna again scored 27/30. In a further
probe of three groups per client, we requested supporting facts alongside
answers. Sonnet got 13/14 and Luna 11/14. For two TypeScript questions Luna
identified both return values correctly but interpreted “fallback” as
the default. The existing rubric expected the result for the specified
status. The original grades stand. Ask explicitly for the value on a
particular input, and check calculations separately.

All [48 sessions](answer-groups.json) are recorded without project contents
or answers. Follow-ups overlap the initial groups and stay out of the initial
totals. The runner checks source fixture identity, schedules and accounting.

```sh
python3 -B benchmarks/answer_groups.py --recorded
python3 -B benchmarks/answer_groups.py --binary ./build/tokensaver
```

The second command prepares fixtures offline. For a metered repeat, add
`--run codex` or `--run claude`. Optional `--stage revised` and
`--stage evidence` rerun only the prepared arm on the corresponding groups.

## Uniform replacements

The [CLI workflow](../docs/reference.md#replace-the-same-text-everywhere)
covers a specific task. The caller chooses the files and old literals and
wants **every occurrence** updated with the same mapping. It cannot decide
whether two names represent the same symbol.

### Matched live sessions

The [fixtures](replacement_sessions.py) migrate API fields, worker settings
and event names in three, five and eight files. Each task specifies two
old names. A separate policy file lists the target release and a preview
release. The checker compares every output file byte for byte, including
longer identifiers, unchanged policy and the exact file list. TokenSaver
prints a diff. The harness checks and applies it inside a disposable copy.

| Client and effort | Control tokens | Prepared tokens | Saved | Passed control / prepared |
| --- | ---: | ---: | ---: | ---: |
| Codex Luna, medium | 103,557 | 17,813 | 82.80% | 2/3 · 3/3 |
| Claude Sonnet, low | 83,247 | 3,438 | 95.87% | 3/3 · 3/3 |
| Both, including cache reads | 186,804 | 21,251 | 88.62% | 5/6 · 6/6 |
| Both, excluding cache reads | 37,331 | 8,579 | 77.02% | 5/6 · 6/6 |

All six prepared sessions were cheaper. Three reached 90%, all on Sonnet.
Controls used the smaller native setup with project edits enabled. Claude
had read, search and edit tools without a shell. Codex had its workspace
sandbox. The native Codex API case failed the final file check. The
[records](replacement-sessions.json) count 50 native tool calls, including
failed calls. Prepared sessions used the standalone patch helper with no
tools. Totals include reported input and output. This comparison changes
the client setup as well as the edit format. It excludes any subsequent
human review, agent review or testing. It measures selected tasks with a
known scope and gives no general MCP or billing estimate.

**Codex sensitivity.** At low effort, all three native controls passed and
**none** of the three prepared replies produced an applicable diff. These
used 96,339 and 16,975 tokens respectively. One additional low-effort API
probe with alternate instructions returned `[]` (5,647 tokens). The
medium-effort comparisons above are follow-ups on the same cases, selected
after those failures. They are exploratory. They exclude the cost of the
failed experiments. No effort setting is changed automatically.

### Kiro CLI credits

Both Kiro arms used the same tool-free reader on the API and event cases.
The control was the existing `patch prompt --match` with source windows
and per-line replies. Both sides passed all four pairs.

| Model | Per-line credits | Uniform credits | Reduction | Cheaper pairs |
| --- | ---: | ---: | ---: | ---: |
| Kimi K3 | 2.0685 | 1.8011 | 12.93% | 2/2 |
| Grok 4.7 | 1.1658 | 1.1541 | 1.00% | 1/2 |

Grok's event case rose from 0.6048 to 0.6318 credits and from 14.3 to
47.2 seconds. These are single observations. Kiro credits cannot be
converted into session token savings from these events.

### Mechanical replay

On the same [1,937 eligible literals](#checking-every-eligible-literal),
both the direct local command and uniform proposal independently produced
1,936 verified diffs. The per-line workflow passed 1,925. One case remained
unavailable in both formats. Returned hunks were checked against both
original and independently substituted source. The direct command requires
no model when the caller already knows both values.

Counting the prompt **and synthetic reply** with `o200k_base` on the
1,925 comparable cases gave 2,072,819 per-line tokens and 343,246 uniform
tokens. The [replay](replacement-replay.json) saved 83.44% in aggregate,
77.40% at the median and at least 90% in 206 cases. Every comparable
case was smaller. The eleven additional uniform cases used 2,783 tokens
and are excluded from that ratio. This measures payload size only.

Run offline from the project root with the benchmark dependencies installed.

```sh
python3 -B benchmarks/replacement_replay.py --binary ./build/tokensaver --all
python3 -B benchmarks/replacement_sessions.py --binary ./build/tokensaver
python3 -B benchmarks/replacement_sessions.py --recorded
```

For a fresh paid run, add `--run codex`, `--run claude`, `--run kimi-k3` or
`--run grok-4.7` to the second command. The runner uses disposable synthetic
projects and the current client login. Codex defaults to medium for this
study and Claude to low. The original Codex medium follow-up ran proposals
first and controls separately. The runner alternates order on fresh pairs.

## Packing repeated rows

The [original replay](pack-replay.json) treats each of the 27
[command captures](#hook-path-reduction) as a complete text file. All CLI
results, including eleven unchanged files, expanded back to the original
bytes. A second implementation in Python checked the expanded lines.
All 27 MCP results matched the CLI after reassembly. Eight needed a second
page. The replay ran 35 calls with the default limits and no cache.

| Comparison using o200k_base | Before | Returned | Reduction | Median | Smaller | ≥90% saved |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Original CLI pack, output only | 153,059 | 41,494 | 72.89% | 48.33% | 16/27 | 6/27 |
| Original MCP pack with paging vs cat, arguments and results | 153,163 | 42,570 | 72.21% | 47.56% | 16/27 | 6/27 |
| Previous CLI pack, output only | 153,059 | 29,556 | 80.69% | 79.87% | 22/27 | 8/27 |
| Previous MCP pack with paging vs cat, arguments and results | 153,163 | 30,226 | 80.27% | 79.72% | 22/27 | 8/27 |
| Current CLI pack, output only | 153,059 | 24,039 | 84.29% | 89.74% | 22/27 | 12/27 |
| Current MCP pack with paging vs cat, arguments and results | 153,163 | 24,693 | 83.88% | 89.53% | 22/27 | 12/27 |

The [current replay](pack-replay-v3.json) adds a candidate for numeric
cycles. Four CLI responses shrank and the remaining 23 held steady.
Every result expanded to the original bytes, and reassembling all 30 MCP
calls reproduced the CLI output. The independent decoder also checked
each encoded result against the full capture.

The [previous replay](pack-replay-v2.json) uses wider repeat blocks and
versioned tables for irregular records. All 27 files expanded exactly.
Compared with the original, ten CLI results shrank and 17 stayed unchanged.
MCP needed 30 calls. A trial table for rsync used fewer bytes but added two
pages. The encoder now checks the line budget before replacing ranges.
The first attempt at wider blocks made tree and rsync larger. The encoder
now checks against the shorter blocks before accepting a wider one.

All rows include headers. MCP also counts each continuation
argument, its cursor and all page headers. Cursor token lengths vary
slightly with the temporary project path. A refusal would count its
response plus a full file read. Go test uses the reconstructed console
output. This replay applies pack to every file. It does not choose the
best result after comparing strategies. A targeted search can cost
substantially less.

### Live log questions

[Recorded sessions](pack-sessions.json) compare two read-only tasks on
Codex Luna and Claude Sonnet at low effort. One uses invoice log 06 from
the known verbose suite. The other uses generated build records with
descending artifact numbers and one exceptional row. Both tasks require
exact values from a failure and a separate numbered record. We supplied
the lookup key from the question to `--keep` before running the model.
Native uses the lean inspection configuration. The two prepared arms
use the standalone reader without tools. Each cell covers two tasks.

| Client and workflow | Total tokens | Reduction vs native | Exact answers |
| --- | ---: | ---: | ---: |
| Codex native | 56,909 | — | 1/2 |
| Codex pack | 11,399 | 79.97% | 1/2 |
| Codex pack with keep | 11,541 | 79.72% | 2/2 |
| Sonnet native | 41,440 | — | 2/2 |
| Sonnet pack | 2,574 | 93.79% | 2/2 |
| Sonnet pack with keep | 2,443 | 94.10% | 2/2 |

Keeping the requested row visible used **13,984 vs 98,349 tokens** across
four comparisons, down **85.78%**. Excluding cached input the reduction
was **69.72%** (32,229 → 9,760). Two of four saved at least 90%.
Plain packing missed the artifact field in Codex. The native Codex run
missed the other three fields on that task. Keeping the requested record
literal passed all four checks. This small pilot does not demonstrate
general accuracy or session savings for MCP, arbitrary logs or editing.
Use `--keep` or direct reads for values inside a repeat block.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 -B benchmarks/pack_replay.py --binary ./build/tokensaver
python3 -B benchmarks/pack_sessions.py --binary ./build/tokensaver
# Optional live runs using the installed CLI subscriptions
python3 -B benchmarks/pack_sessions.py --binary ./build/tokensaver --run
```

## Combined source lookups

### Offline retrieval

The [recorded replay](selection-replay.json) pairs consecutive distinct
function names by declaration order within each Go file at revision
`315643960648397cba7511483e8df44add98eeef`. Each question requests the
first three lines plus every line containing either name, expanded to the
enclosing function or two lines on each side of a hit outside a function.
The independent Go AST check verified all 618 results byte for byte, across
2,952 disjoint spans. Of these questions, 70 required paging. The 705 calls
include all continuations.

| Alternative | Tokens before | With select | Reduction | Smaller requests | At least 90% saved |
| --- | ---: | ---: | ---: | ---: | ---: |
| Read the file once | 1,593,022 | 699,006 | 56.12% | 598/618 | 9/618 |
| One fixed-string search plus exact ranges | 755,656 | 699,006 | 7.50% | 607/618 | 0/618 |
| Exact ranges already known | 663,828 | 699,006 | −5.30% | 0/618 | 0/618 |

The two range baselines use a single `sed` command with perfect boundaries.
The search baseline also counts one `rg` invocation for both literals.
Counts use `o200k_base` on command strings or serialized MCP arguments and
returned text, including labels and cursors. Cursor digests bind to the
temporary project path, so token counts and close comparisons vary slightly
between runs. A refused selection would cost the failed attempt plus a full
file read. These are lookup costs only. No model chose a tool, determined
the selectors or answered questions in this replay.

### Live answer checks

Two new questions ask for exact results of successive calls in Go's
`strings/reader.go` and Python's `bisect.py`. Each comparison used a fresh
project with the same public library file and question. The native client
could inspect it. The reader received both selected functions up front
with no tools. The study supplied the two search terms and alternated
which mode went first. This compares complete workflows, including tool
availability and instructions. It cannot isolate the effect of `select`.
[Recorded rows](selection-sessions.json) include failed answers. Surrounding
whitespace is ignored, but every requested field must match exactly.

| Client | Native usage | Reader usage | Reduction | Exact native | Exact reader |
| --- | ---: | ---: | ---: | ---: | ---: |
| Codex Luna | 27,037 tokens | 11,867 tokens | 56.11% | 2/2 | 0/2 |
| Claude Sonnet | 25,934 tokens | 3,295 tokens | 87.29% | 1/2 | 1/2 |
| Kiro Kimi K3 | 2.4070 credits | 1.8981 credits | 21.14% | 1/2 | 1/2 |
| Kiro Grok 4.7 | 2.7225 credits | 1.2629 credits | 53.61% | 0/2 | 2/2 |

Codex Luna and Claude Sonnet used low effort with the lean native
configuration and the standalone helper in read mode. Totals include
cached input and output. Subtracting cache reads, Codex went from 9,852
to 7,643 tokens (22.42% less) and Claude from 8,850 to 3,295 (62.77% less).
Kiro reports credits and final context occupancy, so its rows measure
credits only. Each row covers just two examples. No overall coverage,
session savings rate or quality guarantee follows from these numbers.

No reader run both passed and saved at least 90% of its native usage.
As a sensitivity check, charge the measured native usage again for every
incorrect reader answer. Under that assumption Codex costs **43.89% more**
and Kimi costs **26.32% more** than native alone. Claude still saves 36.32%
and Grok saves 53.61%. This assumes perfect failure detection. A native
retry can also fail. TokenSaver does not detect wrong answers or spend
quota retrying them automatically.

**The Codex reader regressed on both questions.** In a separate repeat it
returned 0 bytes for a partial read that yields 1 with `io.EOF`, and index 2
for a search that returns 1. Direct execution confirmed those expected
values. A medium-effort repeat corrected the index only. A follow-up
putting the question before the source and reminding the model about
argument defaults and partial results passed both checks in Sonnet and
neither in Luna. These exploratory retries are outside the table. Only
the original paired runs contribute to the percentages. Use a runnable
test to confirm state changes, boundary cases and exact return values.
Keep tools available when the agent needs to check the answer.

To reproduce the lookup replay, use the pinned Git history, Go,
`ripgrep`, `sed` and Python with `tiktoken`. The live fixtures check hashes
for the library files from Go 1.27.5 and Python 3.14.10 before any provider
call. The default report reads the recorded data offline. Adding
`--binary` builds a preview. Only `--run` sends the public questions and
source to providers and uses quota. Repeat `--client` to choose clients.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 -B benchmarks/selection_replay.py --binary ./build/tokensaver
python3 -B benchmarks/selection_sessions.py
python3 -B benchmarks/selection_sessions.py --binary ./build/tokensaver
# Optional live Kiro comparison
python3 -B benchmarks/selection_sessions.py --binary ./build/tokensaver --run --client kimi-k3 --client grok-4.7
```

## Kiro CLI with Kimi and Grok

Kiro CLI 3.14.0 reported credits and final context occupancy in these V3
runs. It did not report cumulative session tokens. All percentages in
this section compare **credits** against the same model with native reads.
The sample is too small to predict savings or accuracy in a typical project.

### Finding a duplicate in a manifest

We ran eight [Kiro reader sessions](manifest-sessions.json) on one synthetic
180-line upload manifest. The reader had no tools. It had to return the
repeated filename, two adjacent names and the failed filename in order,
with leading zeroes intact. We checked all four fields exactly.

| Evidence | Bytes | Kimi K3 credits | Grok 4.7 credits |
| --- | ---: | ---: | ---: |
| Full manifest | 4,343 | 0.97384 | 0.66646 |
| Experimental number lists | 1,411 | 1.68441 | 1.34277 (failed) |
| Table with filename stems | 2,393 | 0.93445 | 0.83239 |
| Duplicate lines, diagnostics and one line of context | 346 | 0.90920 | 0.46867 |

The [duplicate selector](../docs/reference.md#find-duplicate-lines) returned
nine original lines in three windows. Both models passed with full and
selected evidence. The selected evidence used **94 vs 1,084 tokens** with
`o200k_base` (91.33% less). A separate stdio MCP check returned identical
text. These counts exclude the question, instructions and any tool calls.
The actual Kiro credit reductions were **6.64% for Kimi** and **29.68% for
Grok**. A single pair per model cannot predict future credit savings.

The experimental format put decimal suffixes in lists under a common
filename template. It expanded exactly but cost more for both models.
Grok returned only one field. This format was dropped. The selector was
developed after those runs and reused the original controls. Each model
first saw the two complete representations in opposite order. The selector
requires knowing which question to ask. It omits unrelated unique rows.

In a later pair of sessions the current table kept each filename stem
intact, including the full decimal field. Both readers returned all four
answers correctly. Evidence fell from 1,084 to 810 tokens. Against the
earlier raw controls, Kimi used 4.04% fewer credits and Grok used 24.90%
more. For this specific question, the duplicate selector cost less than
either complete representation on both models.

```sh
python3 -B benchmarks/manifest_sessions.py --binary ./build/tokensaver
```

This checks the CLI against MCP and the expected ranges offline. Add
`--run kimi-k3` or `--run grok-4.7` to spend credits on three reader
sessions with raw, packed and selected evidence. The rejected format is historical only.

### Separate questions

Each row totals two fresh sessions on synthetic files. One question asked
for a corrected Python return statement from a failing test log. The other
asked for two nested configuration values. Checks used the same arithmetic
tests and expected fields across all modes.

| Model | Mode | Passed | Tool calls | MCP calls | Credits | Credits saved |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Kimi K3 | Native reads | 1/2 | 3 | 0 | 2.43087 | — |
| Kimi K3 | Optional MCP | 1/2 | 3 | 0 | 2.46212 | −1.29% |
| Kimi K3 | Brief with native tools | 2/2 | 0 | 0 | 1.80070 | 25.92% |
| Kimi K3 | Reader | 2/2 | 0 | 0 | 1.78321 | 26.64% |
| Grok 4.7 | Native reads | 1/2 | 8 | 0 | 2.53508 | — |
| Grok 4.7 | Optional MCP | 2/2 | 4 | 2 | 1.44946 | 42.82% |
| Grok 4.7 | Brief with native tools | 0/2 | 3 | 0 | 1.29939 | 48.74% |
| Grok 4.7 | Reader | 2/2 | 0 | 0 | 0.88485 | 65.10% |

Both models could use native reads in the MCP arm. The instructions suggested
`condense` when useful. Kimi skipped it twice. Grok used it twice without a
tool error. Separate connection checks confirmed a direct Kimi call and a
Grok call through the project registration. Tool counts include load events.

The prepared briefs contained 1,156 bytes in total, including the questions,
from 39,373 source bytes. Grok's two MCP results totaled 754 bytes. These
byte counts compare selections to whole files. Native reads can fetch less.
Grok failed both checks with the brief and native tools available. A cheaper
run can still give a worse result.

The [reader](../docs/reference.md#kiro-cli) uses the same briefs with a
short answer-only instruction and an empty tool list. The instruction,
tool list and evidence all change relative to native reads. This comparison
cannot isolate how much each change contributed.

### Eight questions in one request

Each model saw a test failure, a build error, an upstream error, a diff,
source navigation, a refactor, a configuration lookup and a documentation
lookup. Two questions overlap the separate runs. The grader requires a JSON
array of eight answers before checking each item. Both reader runs passed
all eight checks with no tool calls.

| Model | Native run | Reader run | Credits saved |
| --- | --- | --- | ---: |
| Kimi K3 | Invalid output format, 92 tool calls, 8.42429 credits | 8/8, 0.97546 credits | 88.42% |
| Grok 4.7 | Timed out at 180 s and again at 300 s | 8/8, 0.67536 credits | Unknown |

Kimi's native response could not be graded item by item. It receives no
credit under the strict format check. The high relative saving is against
that failed run. Grok's reader finished in about 19 seconds. The two
native attempts may have consumed credits, but neither returned final
metering. No savings percentage or accuracy comparison is available for
that pair.

### Reproduce

From the project root, inspect the [individual records](kiro_sessions.json)
and [group records](kiro-groups.json) without signing in or using credits.

```sh
python3 -B benchmarks/kiro_sessions.py --recorded
python3 -B benchmarks/kiro_sessions.py --group --recorded
```

Omit `--recorded` to prepare temporary fixtures and profiles with the built
`./build/tokensaver` binary offline. Only `--run kimi-k3` or `--run grok-4.7`
launches live Kiro requests and consumes credits. Add `--group` for the
eight-question comparison. The harness checks the selected model and
agent, completion status, project contents and metering. Each run uses a
temporary agent in its own workspace. Kiro can retain history.

## Reviewed CLI requests

The [ask command](../docs/reference.md#review-and-send-one-request) reproduced
the current `brief` prompts byte for byte on all 41 questions in the standalone
study, including the same trusted-log flags. This **offline** check covered
75,475 prompt bytes. It does not measure fresh model usage or edit accuracy.

```sh
python3 -B benchmarks/ask_replay.py --binary ./build/tokensaver
```

We also tested the command on a new five-line synthetic Python function.
It returned zero for nonpositive quantities and otherwise multiplied the
quantity by the sum of a rate and surcharge. The comment specified a flat
surcharge. For `charge(4, 120, 7)` the required response was exactly
`508|487` (current and intended values). Each row compares one lean native
read-only session with one completed `ask` session on the same model.
The native prompt included a read-only instruction. The prepared side
received the file in the prompt. Codex and Claude used low effort.

| Client | Native | Reviewed | Reduction | Exact answer native / reviewed |
| --- | ---: | ---: | ---: | --- |
| Codex Luna | 12,442 tokens | 5,556 tokens | 55.34% | Yes / Yes |
| Claude Sonnet | 10,888 tokens | 938 tokens | 91.39% | No / No |
| Kiro Kimi K3 | 1.01772 credits | 0.89428 credits | 12.13% | Yes / Yes |
| Kiro Grok 4.7 | 0.57538 credits | 0.44750 credits | 22.23% | Yes / Yes |

Codex and Claude together used 23,330 → 6,494 tokens including cache
reads (72.16% less) or 7,389 → 2,270 excluding them (69.28% less).
Sonnet's prepared answer included the right integers and extra explanation.
The subsequent optional `--expect` check would reject this response.
The Kiro parser initially rejected both models' startup events. It now
checks the active selection during generation and at completion. The table
excludes both unmetered failures and a separate Kimi event-format probe.
These numbers describe the completed pairs on one question. The cost of
all development attempts was higher.

Both Codex and Claude also proposed the same one-line change to
`units * rate + surcharge` and left the guard intact. Both diffs passed
`git apply --check` on the original file. Their 5,764 and 1,200 tokens,
respectively, are separate from the table. There was no native edit control.
The live tests preceded the final local response checks.

### Four questions about one retry incident

Each client received the same four questions together in both runs. We
checked a calculation from Python, a JSON setting, the first exhausted
job in a log and a routing rule in Markdown. Native clients could read
the synthetic project. The [grouped command](../docs/reference.md#review-several-questions-together)
supplied the evidence up front with no tools. Both arms requested an array
of four strings. TokenSaver also checked four local format patterns.
We graded every position by exact value.

| Client | Native | Grouped ask | Saved | Correct native / ask |
| --- | ---: | ---: | ---: | ---: |
| Claude Code Sonnet, low | 12,616 tokens | 1,606 tokens | 87.27% | 4/4 · 4/4 |
| Kiro Kimi K3 | 1.08452 credits | 0.91580 credits | 15.56% | 4/4 · 4/4 |
| Kiro Grok 4.7 | 1.28096 credits | 0.47585 credits | 62.85% | 0/4 · 4/4 |

Excluding cache reads, Sonnet used 2,495 → 1,606 tokens (35.63% less).
Kiro reports credits. Grok's saving compares against an unsuccessful
native run. An invalid array scores zero. The [six observations](ask-groups.json)
retain grades without answer text and cannot distinguish format failure
from four wrong answers in that run. These are single pairs in one small
project. They do not estimate general coverage, reliability or billing.

The [runner](ask_groups.py) verifies a fixed synthetic draft before sending.
Both commands below are offline. Add `--run claude`, `--run kimi-k3` or
`--run grok-4.7` to the second command for two metered sessions.

```sh
python3 -B benchmarks/ask_groups.py --recorded
python3 -B benchmarks/ask_groups.py --binary ./build/tokensaver
```

## Standalone CLI comparison

The [optional helper](../docs/reference.md#one-standalone-request-with-codex-or-claude-code)
reduced whole-session tokens by **90.85%** against the
[47 earlier native runs](#combined-session-results). **45 of 47**
prepared sessions were cheaper and passed their checks. This is a result
on selected short tasks, including cached input. It combines prompt
preparation, different system instructions and less client functionality.
It cannot predict the effect of connecting an MCP server, billing or
coverage across arbitrary projects.

| Individual sessions | Earlier native | Standalone | Saved | Passed native / standalone |
| --- | ---: | ---: | ---: | ---: |
| Codex CLI, Luna | 1,412,180 | 136,388 | 90.34% | 21/23 · 22/23 |
| Claude Code, Sonnet | 501,584 | 38,638 | 92.30% | 19/24 · 23/24 |
| Combined | 1,913,764 | 175,026 | 90.85% | 40/47 · 45/47 |
| Same sessions excluding cache reads | 323,302 | 141,234 | 56.32% | 40/47 · 45/47 |

The median pair saved 91.67%. All 47 used fewer tokens. Of the 33
saving at least 90%, 31 passed the prepared check and 28 passed on
both sides. The 41 questions saved 90.63% in aggregate and the six
edits saved 92.02%. The revised run kept all passing results from
both the earlier native and earlier prepared sessions. The client event
parsers counted 109 native tool calls and none in the revised run.

**Two failures in this round.** Sonnet missed the navigation check asking
which status and fallback string a TypeScript function handles. Luna's
five-file delay migration yielded an applicable diff that failed the
import or syntax check. Both failed in the earlier native and prepared
runs too. Charging a full native attempt for each failure would raise
usage to 278,076 tokens (85.47% saved). This models the cost of a retry.
Neither detection nor a successful fix is guaranteed. Both cases passed
in [separate follow-ups](#matched-branches-and-five-file-changes).
The original totals include both failures.

### Rejected Codex startup change

We [repeated all 23 Codex cases](standalone-startup.json) using the
same fixture digests, prompt sizes and effort levels as the revised
standalone study. The candidate also disabled `goals`, `view_image`,
`sleep_tool` and `tool_suggest` for each invocation of Codex CLI 0.169.0.
It used 118,222 tokens including cache reads, down 13.32% from 136,388.
Only 20 of 23 checks passed, down from 22. It gained the delay migration
and lost the refactor, URL parsing and shipping checks. The comparison
uses historical controls and cannot attribute individual mistakes to
the flags. The exported helper retains its existing settings.

### How much comes from the client setup?

We ran [ten additional native sessions](standalone-native.json), one
per workflow family, alternating clients. They used the smaller
instructions and discovery settings, with project inspection enabled.
Claude had Read, Grep and Glob. Codex had a read-only shell. All ten
native and prepared answers passed. The prepared sessions in both rows
are the same ten results already counted above.

| Native settings for the same ten tasks | Native | Prepared | Saved | Pairs saving 90% or more |
| --- | ---: | ---: | ---: | ---: |
| Earlier native controls | 424,408 | 32,848 | 92.26% | 8/10 |
| Smaller native setup | 168,206 | 32,848 | 80.47% | 4/10 |

The second comparison excludes much of the startup advantage. It still
changes how evidence is obtained, tool availability and the instruction
to inspect files. This is a small calibration sample, with different
tasks assigned to each client. It does not isolate compression alone.

### Reproduce the standalone study

The [runner](standalone.py) used Codex CLI 0.169.0 with `gpt-6-luna`
and Claude Code 2.1.341 with Sonnet. It matched the original model,
effort, grading rules and fixture digest for each trial. Each request
was separate. The synthetic and public-source tasks include related
variants, such as naming a file versus identifying it from a function.
We reused historical controls across prompt revisions. Cache warmth,
model updates and run-to-run variations can affect the comparison.

Both [recorded rounds](standalone.json) include failures. The initial
version saved 85.85% but passed only 37/47, losing six previously
passing native results. A diagnostic repeat produced an explanation
after a correct return statement. The task required code only. We
kept the grading rules, asked for one direct response in the required
format and reran all 47 with the revised instructions. This is a
development set. No independent holdout or time savings are implied.
The script also rejects empty input. We tested its text mode separately
from the JSON event stream used for accounting.

```sh
python3 -B benchmarks/standalone.py --recorded
# Offline fixture validation using a local build
python3 -B benchmarks/standalone.py --binary ./build/tokensaver
```

Fixture preparation uses local Go and Python sources, Node, an npm
installation (override with `--npm`), Git and Linux Bubblewrap.
Only `--run codex` or `--run claude` sends the corresponding prepared
requests to a provider. Use `--case workflows/0` to narrow a run.
`--calibrate codex` and `--calibrate claude` each start five native
sessions and also consume quota. Live commands emit JSON lines.

## Matched branches and five-file changes

We revisited the two failed standalone tasks. Both passed with different,
manually selected modes. Keep the original 45/47 score. We knew which
tasks failed, and the helper does not automatically detect these mistakes
or choose a successful retry.

### Matched input and return value

The two navigation questions ask for a status and a fallback string. A
reader could interpret fallback as the default. The original check pairs
the status with the return value **when the condition holds**. An optional
[standalone pair mode](../docs/reference.md#one-standalone-request-with-codex-or-claude-code)
makes this interpretation explicit. Use it only when that is what you want.

Sonnet and Luna both returned the default in a control-flow prompt trial
(6,485 tokens, 0/2 correct). With the same evidence and the explicit pair
interpretation both passed the unchanged checks (6,452 tokens, 2/2).
The earlier native sessions used 54,016 tokens and passed one check.
That is **88.06%** less including cached input and **48.39%** less
excluding cache reads. These were two variants of the same small function.

### Migration checks

Codex CLI with GPT-6 Luna at medium effort proposed changes to five
Python files per task. A temporary project received each applicable
diff. Independent sandboxed tests checked behavior. Each row includes
all three tasks, including failures. We ran the two line formats in
alternating order and reversed the order for the second round.

| Structured format | Tokens | Delay conversion | Label identity | Pagination |
| --- | ---: | --- | --- | --- |
| Match, first round | 20,324 | Declined | Passed | Passed |
| Numbered, first round | 19,299 | Round trip failed | Passed | Passed |
| Match, added verification | 20,333 | Declined | Passed | Passed |
| Numbered, added verification | 19,455 | Display failed | Passed | Passed |
| Exact blocks | 20,297 | Passed | Passed | Passed |

The extra verification instruction asked for a concrete input, a round
trip where relevant and boundary checks. The delay conversion exposed
different problems on repeats. One patch converted milliseconds twice,
another produced an incorrect display value. The exact-block proposal
used 7,080 tokens on that task and passed. The original native attempt
used 90,974 and failed. This is a useful recovery example, but a failed
control cannot establish equal-quality savings. We have no matched Luna
native controls for the other two tasks in this comparison.

**Prefer exact blocks for small migrations.** Line formats can select a
specific duplicate or restrict the editable lines in a long file. They
saved little here and were less reliable on the conversion. Check the
[usage limits](../docs/reference.md#structured-line-edits) and run tests.

### Development attempts and reproduction

A repeat with the original settings reproduced the Sonnet answer
`422 ok` (897 tokens) and a Luna refusal (6,229). On the delay task,
three earlier structured proposals used 19,849 tokens. One numbered
proposal passed. A matched proposal dropped the default, and another
lost indentation. Matched replacements now inherit the original line's
leading spaces and tabs. Including these development attempts and all
rows above, the follow-up cost 139,620 reported tokens. The experiments
overlap and do not form a new 47-task comparison.

The [recording](coordinate-sessions.json) contains the structured and
paired trials. The [runner](coordinate_sessions.py) replays the recorded
totals or checks nine reference diffs offline. The offline check needs
Git, Python and Linux Bubblewrap. It also prepares both questions without
grading any model responses.

```sh
python3 -B benchmarks/coordinate_sessions.py --recorded
python3 -B benchmarks/coordinate_sessions.py --binary ./build/tokensaver
```

Adding `--run pair` sends the two questions to the original Sonnet and
Luna clients. `--run migrations` sends six Luna requests using the latest
line instructions. `--run exact` sends three Luna requests. Each consumes
provider quota. No source text or raw model proposal is kept in the recording.

## Structured Codex proposals

With the [structured option](../docs/reference.md#structured-proposals-with-codex),
Codex CLI 0.169.0 with GPT-6 Luna at low effort passed **6/6** on both
sides. All six prepared sessions were smaller. None reached a 90%
reduction. Native sessions used 23 model tool calls and the proposals
used zero. These are six development tasks with named files, explicit
requirements and small inputs. They give no estimate of everyday coverage.

| One session per task | Native tokens | Proposed tokens | Saved | Both passed |
| --- | ---: | ---: | ---: | ---: |
| New files and mixed edits | 72,998 | 17,798 | 75.62% | 3/3 |
| Fix three modules and write a test | 130,181 | 20,106 | 84.56% | 3/3 |
| Total including cached input | 203,179 | 37,904 | 81.34% | 6/6 |
| Same sessions excluding cache reads | 44,152 | 37,904 | 14.15% | 6/6 |

The first three pairs reuse the [native controls below](#new-files-and-mixed-edits).
The other three use the reservation, room-night and catalog-link examples
from [new_edits.py](new_edits.py) with an extra requirement to create a
regression test. The two requests share a single session on **both** sides.
The runner alternated which side ran first. It checked each fix against
independent behavior tests in a read-only Bubblewrap sandbox and ran the
generated test on the result. It then restored each original module in
isolation and required the generated test to report a failure without
crashing. Both final approaches caught all nine restored defects.

The prepared side used the standalone helper and supplied project evidence
up front. Native sessions had read and edit tools. Usage includes input
and output as reported by Codex. It excludes review, external testing and
local diff generation. Cache warmth, different prompts, available tools
and earlier controls all affect the comparison. A failed CLI invocation
returned no final usage. The two outstanding requests were then completed.
That interruption is excluded from the matched totals, which do not
represent the cost of all development runs.

### What failed during development

- The first schema bound the snapshot ID but allowed empty original lines
  on existing files. The JavaScript reservation proposal failed validation.
  A diagnostic repeat also supplied empty old lines for all three existing
  modules. Five out of six passed in the first round.
- A separate schema rule for each target type fixed the JavaScript case.
  The Python room-night code passed, but its new test failed on correct
  code. This round also passed five out of six.
- The final instruction asks the model to trace tests against both versions
  for multi-part requests. We reran those three proposals. The other three
  prompts were unchanged and their results were reused. All six passed.
  One run per condition cannot establish that the prompt caused the change
  or that results will repeat.

Read the [measurements](structured.json) and [runner](structured.py) or
check reference proposals locally. The offline replay needs a built
binary, Git, Linux Bubblewrap, Python, Node and PHP.

```sh
python3 -B benchmarks/structured.py --recorded
python3 -B benchmarks/structured.py --binary ./build/tokensaver
```

Only `--run` uses a provider. `--run original` sends three proposals and
`--run combined` starts six sessions, including three native edits in
temporary projects. Add `--prepared-only` to the combined run to omit
native controls. Live requests use the current prompt.

## New files and mixed edits

**Claude Code Sonnet passed 3/3 with both methods.** The
[creation prompt](../docs/reference.md#propose-new-files) used 86.86%
fewer whole-session tokens, counting cached input. Excluding cache reads,
Sonnet used 9,276 vs 5,302 tokens. Codex Luna lost passing results at both
efforts with the original array format. The
[structured comparison](#structured-codex-proposals) covers the same tasks
with the newer Codex helper.

| Client and effort | Native → proposed tokens | Passed native → proposed | Saved | With native retry |
| --- | ---: | ---: | ---: | ---: |
| Sonnet low | 40,353 → 5,302 | 3/3 → 3/3 | 86.86% | 86.86% |
| Luna low | 72,998 → 17,328 | 3/3 → 1/3 | 76.26% | 12.64% |
| Luna medium | 73,461 → 17,703 | 3/3 → 2/3 | 75.90% | 39.62% |

No pair reached 90%. The last column charges the entire measured native
session again for each failed proposal. This is a cost estimate. The
helper never retries automatically. The medium run repeats the same
three tasks and stays separate from the low-effort comparison.

We asked for a Python regression test, a JavaScript module extracted
from an existing file, and two PHP modules from a short spec. Each pair
started with identical files. The native CLI could inspect and edit them.
The prepared CLI received a self-contained prompt with an explicit set of
paths, returned JSON without using tools and left the project untouched.
The harness applied accepted diffs in temporary projects. Both arms ran
the same external checks in a read-only Bubblewrap sandbox. The checks
require the Python test to catch three seeded defects, the JavaScript
caller to use the extracted implementation, and PHP to preserve order,
collisions and the valid slug `0`. The model sessions exclude external
test execution and human review.

At low effort the initial generic patch instructions passed 2/6 proposals.
A diagnostic Codex rerun with revised user instructions alone returned
`[]` on the Python task. The dedicated creation instructions passed 4/6,
including all three Sonnet tasks. Codex returned the wrong snapshot ID
on JavaScript and declined PHP. At medium effort it declined JavaScript.
An alternate format ending with a template passed 4/6 at low effort, but
a Codex JavaScript proposal applied and failed behavior checks. We kept
the earlier format. The two low-effort clients share their respective
native controls across prompt revisions. These are development examples
with one trial per condition. They do not establish general accuracy.

Inspect the [recorded runs](create_sessions.json) or repeat the offline
reference checks from the project root with a built binary, Git, Linux
Bubblewrap, Python, Node and PHP.

```sh
python3 -B benchmarks/create_sessions.py --recorded
python3 -B benchmarks/create_sessions.py --binary ./build/tokensaver
```

Adding `--run claude` or `--run codex` uses quota for six sessions, including
native writes to temporary projects. Add `--medium` for medium-effort Codex.
Use `--prepared-only` with `--run` for just the three proposals. Live runs
exercise the current prompt. Historical attempts remain in the records.

## Small multi-file edits

[Preparing a complete prompt and asking for an exact-text proposal](../docs/reference.md#propose-a-small-edit-without-model-tool-calls)
saved **89.85% of whole-session tokens** across eight small, named-file
changes in Claude Code 2.1.341. Both approaches passed all eight behavior
checks. Six pairs saved at least 90%. Median savings were 90.36%.

| Sonnet at low effort | Native edit | Exact text | Saved | Passed native / prepared |
| --- | ---: | ---: | ---: | ---: |
| Five existing tasks | 83,848 | 9,123 | 89.12% | 5/5 · 5/5 |
| Three new tasks | 55,424 | 5,015 | 90.95% | 3/3 · 3/3 |
| All eight, including cache reads | 139,272 | 14,138 | 89.85% | 8/8 · 8/8 |
| Same sessions excluding cache reads | 27,993 | 14,138 | 49.49% | 8/8 · 8/8 |

Both sides used the same short system prompt and the same requirements
and target paths. Native used Read, Grep, Glob and Edit for 54 calls.
The proposal used the complete targets with no model tools and returned
JSON. Model output fell from 8,035 to 4,283 tokens. Fewer tool turns
avoided repeated cached context. These figures describe usage reported
by the client. They do not predict subscription charges.

The [runner](patch_sessions.py) rotated the starting method across cases,
using a fresh temporary project each time. It checked the generated diff
with Git, applied it only inside the fixture and ran tests with read-only
project access in Linux Bubblewrap. Native edits ran the same tests.
Tests run outside measured sessions. Each original fixture failed before
the reference fix. The [new cases](new_edits.py) cover JavaScript stock
reservations, Python hotel nights and PHP catalog links. Each has three
files and checks boundary cases. These are synthetic tasks with known
targets. They do not test finding the right files, writing new files,
interacting with tools after a failure or integrating a large change.

**Keep exact text as the default.** In the same trial,
[`--numbered`](../docs/reference.md#edit-by-original-line-number) used
13,951 tokens, but declined the retry and reservation tasks. Only three
pairs both passed and saved at least 90%. Charging the observed native
session once for each decline would raise the total to 49,982 tokens,
saving 64.11%. This is a sensitivity calculation. No retry ran.
On an [offline replay](numbered-replay.json), the two reference formats
produced byte-identical diffs for all eight changes. The numbered prompts
and reference replies used 3,703 versus 4,113 tokens with `o200k_base`.
That smaller payload did not predict live correctness.

**Free OpenCode** completed one [six-file migration pair](patch-opencode.json)
with `opencode/deepseek-v4.1-flash-free`. Both passed. Native used 23,381
tokens and exact text used 9,403 (59.78% less). This includes separately
reported reasoning, which grew from 806 to 4,546 tokens. Both reported
zero cost. The provider reached its free limit on the numbered attempt,
so there is no third score. The OpenCode run allowed reads and used a
different client. It stays separate from the Claude figures.

### Combined self-contained Claude sample

Counting the eight exact-text changes once alongside the
[seven short-answer groups](#short-answers-in-a-single-request) gives
**388,079 → 27,724 tokens (92.86% less)**, or 207,735 → 27,724
(86.65% less) excluding cache reads. All 15 prepared sessions were
cheaper and passed their checks. Twelve of 15 saved at least 90% with
both sides passing. Native passed 24/30 questions and 8/8 edits.
Prepared passed 30/30 questions and 8/8 edits.

These two studies used different task-specific prompts and permissions.
They measure selected, self-contained requests in a separate CLI mode.
They cannot establish overall agent coverage or savings from enabling
MCP. The [broader 47-pair comparison](#combined-session-results)
includes overlapping tasks and remains separate.

Inspect [recorded Sonnet sessions](patch-sessions.json) or verify local
reference changes without calling a provider.

```sh
python3 -B benchmarks/patch_sessions.py --recorded
python3 -B benchmarks/patch_sessions.py --binary ./build/tokensaver --suite original
python3 -B benchmarks/patch_sessions.py --binary ./build/tokensaver --suite fresh
python3 -B benchmarks/numbered_replay.py --binary ./build/tokensaver --new-edits
```

The reference runs require Git, Linux Bubblewrap, Python, Node and PHP.
The token replay needs tiktoken and its `o200k_base` data. Adding
`--run` to either suite spends Claude quota on all three methods.
Use `--opencode-migration --run` with the session runner for just the
migration on the checked free model. Live runs print JSON lines without
model answers or source text.

## Short answers in a single request

**Claude Code Sonnet used 94.54% fewer whole-session tokens on seven
groups of short, read-only questions.** Six groups saved at least 90%.
The prepared run answered 30/30 correctly. This result applies to
[self-contained prompts with tools disabled](../docs/reference.md#batch-short-questions-from-a-terminal).
It does not measure open-ended coding, edits, automatic MCP use, or
coverage across everyday agent work.

| Claude Code 2.1.341 | Native | Prepared | Saved | Passed native / prepared |
| --- | ---: | ---: | ---: | ---: |
| Six groups of four workflow questions | 239,230 | 11,452 | 95.21% | 24/24 · 24/24 |
| One group of six checkout questions | 9,577 | 2,134 | 77.72% | 0/6 · 6/6 |
| Combined, including cache reads | 248,807 | 13,586 | 94.54% | 24/30 · 30/30 |
| Same sessions excluding cache reads | 179,742 | 13,586 | 92.44% | 24/30 · 30/30 |

The native checkout reply failed the required JSON format. Its six
answers receive no credit. Every other group passed on both sides
and saved over 90%. Median group savings were 94.18%. Native used
43 tool calls. Each prepared group used one local draft and zero model
tool calls. The calculation includes client input, model output and
cached tokens, including cache writes. It is not a billing estimate.

Both sides used the same groups, questions, read-only instructions,
response format, short system prompt and low effort. Native had Read,
Grep and Glob. Prepared received the local evidence with no tools.
This measures the combined effect of preloading and tool selection.
An incomplete draft can produce a confident wrong answer. Verify facts
before relying on them. Keep tools available when the work needs them.

### What changed between trials

The [runner](answer_packets.py) reuses the [group fixtures](grouped.py).
The [recorded sessions](answer-packets.json) include the following
overlapping comparisons. Each has four groups covering 18 questions.
Treat repeated runs on known cases as development evidence.

| Client and prompt | Native | Prepared | Passed native / prepared | Lost native passes |
| --- | ---: | ---: | ---: | ---: |
| Sonnet, numbered lines and read tools | 128,868 | 19,018 | 11 · 11 | 0 |
| Sonnet, JSON and read tools | 127,803 | 18,378 | 12 · 17 | 1 |
| Sonnet, JSON without prepared tools | 127,803 | 8,017 | 12 · 18 | 0 |
| Codex Luna, JSON | 358,509 | 86,656 | 18 · 17 | 1 |
| Codex, verify answers | 358,509 | 86,764 | 18 · 17 | 1 |
| Codex, trace branches | 358,509 | 86,734 | 18 · 17 | 1 |
| Codex, trace branches and verify edits | 358,509 | 86,603 | 18 · 15 | 3 |

The first Sonnet run did not distinguish a format failure from an
incorrect answer. JSON runs record format failures and unresolved slots
separately. The first four tool-free prompts reused the JSON native
controls. Three additional pairs covered the other 12 workflow questions.
Both arms passed all 12, using 121,004 and 5,569 tokens respectively
(95.40% less). All questions came from existing synthetic fixtures.
These runs are separate from the 47 individual pairs below.

Codex CLI 0.169.0 used `gpt-6-luna` at medium effort in a read-only
sandbox with tools available. The first JSON run saved 75.83%. In
a separate diagnostic repeat of the second group with verification
guidance (21,602 tokens), Codex answered `409 ok` even though the 409
branch returns `guest`. That question's wording about a fallback can
suggest the default. The full function was present. Tracing the branch
corrected the answer but lost an arithmetic edit. Combining both
instructions lost three passing answers. Those prompt variations stay
in the benchmark only. For Codex, the [numbered groups](#grouped-questions)
remain our better tested choice. A structurally valid response can
still be wrong.

Run the following offline to inspect the totals and verify local draft
preparation. The last command reports the broader 47 individual pairs
with a client breakdown and cache-adjusted totals.

```sh
python3 -B benchmarks/answer_packets.py
python3 -B benchmarks/answer_packets.py --dry-run remaining --binary ./build/tokensaver
python3 -B benchmarks/session_budget.py --latest-edits
```

Use `--run STAGE` instead of `--dry-run STAGE` only to contact the
configured providers and consume quota. The `reader`, `array`, `packet`
and `remaining` stages use Claude. The `codex` stage runs the paired JSON
comparison. The other Codex stages repeat the prepared arm. Run
`--help` for the complete list. The runner prints one JSON record per
session without saving answer text.

## Searching for code around messages

Use [enclosing source](../docs/reference.md#find-the-code-around-a-message)
when you need to understand every place a literal appears. A simple
search is usually cheaper if you only need the location.

The [offline replay](scope_replay.py) uses 129 production Go files at
`315643960648397cba7511483e8df44add98eeef`. It takes evenly spaced
ranks among sorted names and error message prefixes, giving 140 function
names and 60 message queries. An independent Go parser checks all
matching lines, complete enclosing functions with documentation, and
up to two neighboring lines on either side of hits outside functions.
These are **prompt input** counts using `o200k_base`. There are no
agent sessions in this replay.

| CLI strategy | Verified | Tokens with fallback | Reduction vs full files | Smaller | Saved at least 90% |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Default limits](scope-default.json) | 158/200 | 1,482,384 | 21.84% | 157/200 | 22/200 |
| [Allow one size-guided retry](scope-retry.json) | 200/200 | 561,049 | 70.42% | 199/200 | 22/200 |

The full-file comparison costs 1,896,721 tokens, charging each matching
file once per question. A refusal incurs its diagnostic and a full read
of those files. No incomplete reply passed. The second run charges
diagnostics and retry arguments. It raised limits only to the reported
size for 42 source requests and seven ordinary searches. A real agent
could narrow the search instead, especially for common words.

An ideal targeted search makes the advantage much smaller. We charged
ordinary `refs` plus just the missing lines, granting perfect knowledge
of ranges and free follow-up calls. With retries, enclosing source saved
2.17% against identical context (573,494 tokens). It used 0.28% more
than the version that skips neighbors outside functions (559,467 tokens).
At default limits, the higher refusal rate made enclosing source 46.76%
more expensive than that second comparison.

### Grouping related messages

The [group replay](scope_groups.py) collects distinct error prefixes
within each Go function, in source order, in groups of two to eight.
For [212 questions in 63 groups](scope-groups.json), a single
`brief --auto` per group cost 80,541 tokens, down **57.09%** from
187,711 for individual prompts. Both approaches returned verified code
for 59 complete groups. A refusal charged a full-file read for the group
in addition to the text already returned. Reading each matching file once
per group cost 173,059 tokens. Only one group saved 90% against that
baseline. These questions deliberately share code. Independent questions
may have little overlap.

Run from the project root with the pinned revision available and
[benchmark dependencies](requirements.txt) installed.

```sh
python3 -B benchmarks/scope_replay.py --binary ./build/tokensaver
python3 -B benchmarks/scope_replay.py --retry --binary ./build/tokensaver
python3 -B benchmarks/scope_groups.py --binary ./build/tokensaver
```

## Multi-file changes by matching line

[Match-based proposals](../docs/reference.md#edit-matching-lines-in-several-files)
let a reviewer specify the allowed files and text. We measured three
different things below. Only the live comparisons include model sessions.

### Combined session results

The [offline summary](session_summary.py) now includes a broader sample of
47 Codex and Claude pairs. It adds the four [two-file edits](#two-file-edits)
and two five-file edits below to [41 question pairs](#comparing-two-implementations).
The `with_latest_edits` group counts one native and one prepared session
per pair. It uses the most recent proposal for the two new tasks, which
reused the initial controls after tuning. The `with_initial_edits` group
uses their first attempts instead. Those groups overlap.

| 47 pairs with the latest proposals | Result |
| --- | ---: |
| Whole-session tokens including cache reads | 1,913,764 → 806,957 (57.83% less) |
| Tokens excluding cache reads | 323,302 → 178,366 (44.83% less) |
| Model tool calls | 109 → 11 |
| Passed the check for that task | 40 → 45 |
| Cheaper | 43/47 |
| Cheaper and prepared answer passed | 41/47 (87.23%) |
| Cheaper and both passed | 36/47 |
| At least 90% fewer session tokens | 0/47 |

Using the original attempts gives 807,128 prepared tokens and the same
pass counts. These are related tasks spanning versions, with different
grading criteria. The sample does not establish coverage across everyday
coding work. As in the earlier summary, OpenCode is separate because it
reports reasoning separately and lacks comparable cache breakdowns. Other
experiments such as grouped questions and opt-in runtime predictions are
reported in their own sections.

### Five-file editing sessions

The [runner](line_edits.py) used one new five-file Python project per
client. Both arms received the task, filenames and literals. Native clients
edited directly. Prepared clients could read files and returned proposals.
The harness checked and applied each diff only inside a temporary project.
It ran [behavior tests](line_behavior.py) with read-only project access
inside Linux Bubblewrap. Each unmodified project failed and each reference
solution passed. Equivalent edits can pass without reproducing the exact
reference text. Tests run outside the measured client sessions.

| Task | Native | First proposal | Revised markers | Full tiny modules | Behavior checks |
| --- | ---: | ---: | ---: | ---: | --- |
| Delay units, Codex Luna | 90,974 | 22,309 | 22,434 | 22,395 | All failed |
| Label identity, Claude Sonnet | 23,397 | 7,452 | 7,519 | 7,195 | All passed |
| Pagination, OpenCode DeepSeek V4.1 Flash Free | 23,522 | 5,612 | 6,336 | Unchanged prompt | Native and revised passed |

In the [initial pairs](line-pilot.json), Codex and OpenCode proposals did
not produce an applicable diff. This lost a passing native result on
OpenCode. The first runner recorded no failure stage or raw answers.
[Marking editable lines separately](line-repeat.json) and clarifying
the example produced a passing OpenCode edit. Codex still failed to
supply the required JSON array. [Including tiny source files in full](line-tiny.json)
changed two prompts. Both proposals then applied. Codex still failed the
behavior checks, as did its native edit. The measurements do not identify
which requirement it missed. The failed sessions count toward token totals.

The latest passing Sonnet and OpenCode proposals used 69.25% and 73.06%
fewer tokens respectively than their original controls. All proposals
used zero model tool calls. These repeats on known tasks cannot isolate
the effect of wording or predict performance on new changes.

A [fresh Codex Luna repeat](line-diagnostic.json) on the delay task
passed the behavior checks in both arms. Native used 88,374 tokens and
the proposal used 22,335 (74.73% less). Excluding cache reads gives
12,089 and 10,687 tokens (11.60% less). Both edits differed from the
reference text. This repeat stays separate from the 47 pairs above.
The original failure remains unexplained. The runner now diagnoses
failed Python checks in a second isolated run and records a fixed label
such as `DELAY_WIRE_TYPE`. This cannot turn a failed result into a pass.

### Checking every eligible literal

The [offline replay](line_replay.py) covered all 1,937 eligible literals
in 129 production Go files at `315643960648397cba7511483e8df44add98eeef`.
We selected identifier-shaped words of at least five characters appearing
as words in two or more files. We then included every literal substring
hit, including strings, comments and longer names, within the limits of
16 target files and 64 matching lines. This is a mechanical substitution
test. It does not establish that every match should change in a refactor.

For each case the checker compared the exact numbered lines and their
context against the originals. It supplied a synthetic replacement reply
and checked every emitted hunk against both original and expected text.
[1,925/1,937](line-replay.json) (99.38%) produced verified diffs covering
17,892 edits. Eleven prompts exceeded budget. One proposed diff triggered
the sensitive-data filter. No returned excerpt or diff failed validation.

| Input comparison | Baseline tokens | Prepared with fallback | Reduction | Cases smaller |
| --- | ---: | ---: | ---: | ---: |
| Question plus raw target files | 21,879,075 | 1,877,915 | 91.42% | 1,925 |
| Question plus `grep -FnH -C 2` | 1,662,021 | 1,595,312 | 4.01% | 743 |

The full-file comparison had 92.02% median savings and 1,322/1,937 cases
saved at least 90%. **Targeted search was usually cheaper** than the
structured edit prompt. Each baseline uses the same known targets and
question. Each refusal incurs the full baseline cost plus any prompt
already returned. Counts use `o200k_base` and exclude client context, tool
round trips, replies and testing. They measure prompt input only.

Run the following offline from the repository root with the benchmark
dependencies installed. The replay requires the pinned Git revision.
Omit `--verify` to skip the Linux sandbox tests and check only known diffs.

```sh
python3 -B benchmarks/session_summary.py
python3 -B benchmarks/line_replay.py --all --grep --binary ./build/tokensaver
python3 -B benchmarks/line_edits.py --verify --binary ./build/tokensaver
```

Adding `--run` to the last command uses the current prompts and the
installed clients, which can consume quota. Use `--client codex`,
`--client claude` or `--client opencode` for one pair and `--prepared-only`
to repeat just the proposal. The runner selects GPT-6 Luna at medium
effort, Sonnet at low effort and the catalog-checked free OpenCode model.

## Comparing functions in different files

Use [explicit name and file pairs](../docs/reference.md#compare-implementations-and-locate-callers)
when the declarations live in different files. Previously, each file had to
declare both names or the draft reverted to a whole-file view. Now each
named file needs its own requested declaration. The view keeps matching
declarations and literal mentions of both names in both files.

### Source selection across 400 pairs

The [replay](paired_files.py) used 200 Go pairs from TokenSaver revision
`315643960648397cba7511483e8df44add98eeef` and 200 Python 3.14.10
standard library pairs. We sorted file and function names, paired opposite
halves, excluded identical files or names and sampled at even intervals.
The Go and Python syntax trees supplied independent declaration spans.
The checker also required every line containing either literal in each
file, matching the original text and position. This is a retrieval test.
The functions need not have related behavior.

| Method | Complete | Tokens with fallback | Reduction | ≥90% fewer |
| --- | ---: | ---: | ---: | ---: |
| Both files and question | 400 | 7,079,177 | — | — |
| Earlier CLI | 31 | 7,083,916 | −0.07% | 0 |
| Earlier MCP | 7 | 7,094,884 | −0.22% | 0 |
| CLI with paired names | 399 | 271,239 | 96.17% | 258 |
| MCP with paired names | 386 | 660,990 | 90.66% | 246 |
| MCP including page retries | 399 | 275,910 | 96.10% | 254 |

[Counts](paired-files.json) use `o200k_base`. CLI includes the complete
prompt. MCP includes JSON arguments, response text, errors and continuation
headers. Each refused or incomplete result incurs an additional full-read
cost in the calculation. The runner never sends these files to a model.
One Python pair triggered the sensitive-data check. No returned draft was
missing required lines. The CLI pooled two per-name budgets. MCP kept its
8,000-character and 200-line defaults. Retrying the 13 budget refusals
took 27 additional calls and recovered all 13. Cursor lengths can vary with
the temporary project path. Python files accounted for 86% of the full-read
tokens. The CLI reduction was 87.32% on Go and 97.56% on Python. These
percentages compare with full reads. An agent using targeted search can
spend much less than that baseline.

### Whole-session checks on two synthetic projects

We ran [two pairs](paired-sessions.json) with the same question and files
on each side. The native client could search and read the project with
[lean instructions](#how-much-comes-from-the-client-setup). The prepared
client received the CLI draft in standalone read mode without tools.
Each used low effort. Codex ran native first and Claude ran prepared first.
Both arms passed all six fields in each answer. Codex identified Python
validators, rejection strings and success calls. Claude identified status
codes, delays and attempt limits in TypeScript.

| Client | Native | Prepared | Saved | Saved excluding cache reads |
| --- | ---: | ---: | ---: | ---: |
| Codex Luna | 24,907 | 5,669 | 77.24% | 40.84% |
| Claude Code Sonnet | 8,076 | 1,226 | 84.82% | 31.55% |
| Combined | 32,983 | 6,895 | 79.10% | 39.37% |

These totals include answers. Excluding cache reads gives 11,373 → 6,895
tokens. The clients also differed in available tools and startup settings.
Two tasks cannot establish general session savings or accuracy.

Both commands are offline by default. Add `--run codex` or `--run claude`
to the [session runner](paired_sessions.py) to spend quota on one pair.

```sh
python3 -B benchmarks/paired_files.py --binary ./build/tokensaver
python3 -B benchmarks/paired_sessions.py --binary ./build/tokensaver
```

## Comparing two implementations

Across **41 recorded Codex and Claude pairs**, the native sessions used
1,607,972 tokens and the prepared sessions used 715,160, **55.52% less**
including cache reads. Median savings were 57.54%. Excluding cache reads
gives 265,247 → 147,538. Model tool calls fell from 83 to 10. These counts
measure token usage. Billing can differ.

- 37/41 prepared sessions used fewer tokens. **36/41 (87.80%)** also
  passed the answer check. Both answers passed in 31 of the cheaper pairs.
- Checks passed in 35 native and 40 prepared sessions. No previously passing
  answer failed in this group. **Zero pairs saved 90%.**
- This is the `with_source` group in [session_summary.py](session_summary.py).
  It adds two implementation questions to the [earlier 39 pairs](#how-often-did-automatic-drafts-help).
  The history spans versions and related tasks. It cannot estimate the
  fraction of all coding work covered. OpenCode reports reasoning separately
  and lacks comparable cache counts, so its results appear separately below.

### Fresh agent comparisons

Each pair used the same public Python 3.14.10 library sources and question
without a filename hint in fresh sessions. We compared native access with a
prepared prompt that still allowed file reads. The [runner](multi_sessions.py)
checks the selected bodies against Python's AST and grades the requested
identifiers exactly. Codex used GPT-6 Luna at medium effort, Claude Code
used Sonnet at low effort and OpenCode used DeepSeek V4.1 Flash Free.

| [Implementation questions](multi-source.json) | Client | Native → prepared tokens | Reduction | Tool calls | Exact answers |
| --- | --- | ---: | ---: | ---: | --- |
| URL tuple constructors | Codex | 42,704 → 44,738 | −4.76% | 1 → 1 | Both passed |
| Path method and attribute | Claude | 25,818 → 6,447 | 75.03% | 4 → 0 | Both passed |
| Windows path locals | OpenCode | 21,369 → 4,875 | 77.19% | 2 → 0 | Both passed |

We also asked for exact return values on specific inputs, checked against
the Python interpreter. The [pilot](multi-pilot.json) used simpler excerpts.
The [second run](multi-traces.json) added possible helpers and local values,
including the URL parameter scheme table. **Input-specific comparisons
remain opt-in** because a prepared answer failed where the native answer
passed in each round. The two failures in the prepared second run went
beyond whitespace differences. The recordings omit raw answers.

| Concrete inputs | Client | Pilot tokens | Pilot passes | Second run tokens | Second run passes |
| --- | --- | ---: | --- | ---: | --- |
| URL with parameters | Codex | 21,193 → 45,443 | Native only | 21,297 → 48,896 | Neither |
| Relative path | Claude | 7,126 → 7,644 | Prepared only | 12,013 → 6,955 | Native only |
| Drive and root | OpenCode | 101,479 → 31,541 | Both | 19,732 → 5,154 | Both |

The pilot used a temporary directory inside the checkout. The second
round ran outside it and OpenCode's context size changed considerably.
Avoid attributing differences between rounds solely to the added context.
Including the second round gives 43 Codex and Claude pairs, 53.02% savings
and one regression. Including the pilot too gives **45 pairs, 1,669,601 →
824,098 tokens (50.64% less)** and two regressions. In both expanded
groups 36 prepared answers passed and used fewer tokens.

### Local replay of paired lookups

The [offline replay](multi_symbol_replay.py) uses 129 Go files at
`315643960648397cba7511483e8df44add98eeef`. We sorted 695 distinct function
names and paired adjacent names once, leaving one unpaired. For each pair
we compared two separate implementation requests against one combined
request. An independent Go AST and literal line search checked the text
and location of every required line. This tests selection on this corpus,
without measuring the model's answer or how often users ask these questions.

| [Recorded selection](multi-replay.json) | Complete | Refused | Incomplete |
| --- | ---: | ---: | ---: |
| Individual questions | 664/694 | 30 | 0 |
| Combined, single budget | 316/347 | 31 | 0 |
| Combined, pooled budget | 337/347 | 10 | 0 |
| Pooled with shared code fences | 337/347 | 10 | 0 |

In all 318 cases where both individual drafts and the final combined draft
were complete, the combined draft was smaller. Total prompt size fell from
326,515 to 276,633 tokens (**15.28%**, `o200k_base`). Before sharing code
fences the combined total was 308,085. Only 48 pairs shared lines, with
156 lines of overlap. The JSON also charges full reads of all matching
files for each refusal. That fallback gives 3,425,838 → 1,827,911 tokens
and can greatly overstate costs for agents using targeted search.

Run the checks offline with the benchmark dependencies installed. The
replay needs the pinned Git revision. The library cases use the installed
Python sources and can change across Python releases. Append `--run` to
either `multi_sessions.py` command to start six real sessions with potential
provider charges.

```sh
python3 -B benchmarks/session_summary.py
python3 -B benchmarks/multi_symbol_replay.py --binary ./build/tokensaver
python3 -B benchmarks/multi_sessions.py --binary ./build/tokensaver
python3 -B benchmarks/multi_sessions.py --binary ./build/tokensaver --trace-inputs
```

## Command rechecks across revisions

We replayed 12 fixed commands on 12 successive first-parent revisions
ending at `3156439`. For each revision the [runner](check_replay.py) copied
only regular Go source files under `internal/` into a temporary repository.
It ran eight sorted numbered ripgrep searches with the Go patterns from
the [numbered search replay](#numbered-searches), plus `git ls-files`,
`git diff --stat`, `git diff --name-only` and `git diff --check`. Diffs
compared the source with the preceding snapshot. The initial diff was empty.
We chose these commands for the study. Actual agent behavior can differ.

Every comparison reran the command. Each CLI baseline used `tokensaver run` and
each MCP baseline used the ordinary `shell` operation through stdio.
The [recording](check-replay.json) uses `o200k_base` on the shell command
string or compact MCP arguments plus output, with fixed sample IDs and
tags to make counts repeatable. It includes first calls, changed results,
refresh headers and unavailable comparisons. Each row uses the same 144
commands. The two modes share the same baseline per interface.

| Interface and mode | Ordinary | Recheck | Reduction | Median | Smaller | Saved ≥90% |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| CLI check | 576,280 | 491,503 | 14.71% | −0.90% | 51/144 | 30/144 |
| CLI delta | 576,280 | 352,749 | 38.79% | 47.93% | 88/144 | 42/144 |
| MCP check | 173,343 | 125,509 | 27.59% | −3.00% | 51/144 | 30/144 |
| MCP delta | 173,343 | 62,574 | 63.90% | 45.26% | 88/144 | 41/144 |

The runner verified 576 responses against independent executions and
ordinary renderings. It checked raw bytes on unchanged markers, applied
edits to the previous body, verified delta revisions and checked refreshed
recall data. It compared fresh renderings with only random recall IDs
normalized. All 144 baseline commands exited 0. Failure behavior has
separate Go tests. The MCP and CLI output budgets differ. Compare each
mode with its own baseline.

Both check runs had 62 unchanged markers. Some still cost more than the
ordinary response, particularly empty `git diff --check` output. All 12
`strings.` searches returned `check unavailable` in both modes. They
contributed 306,083 of the 576,280 CLI baseline tokens. The first 12
requests cost more in every arm. Delta requires software to retain and
decode results. No model ran, so these figures do not measure model
accuracy, real adoption, usage fees or whole-session savings.

Run from a full clone with the benchmark Python dependencies, Git and
ripgrep. The study uses a temporary shell-enabled stdio server and
isolated storage. No source from the historical snapshots is executed.

```sh
python3 -B benchmarks/check_replay.py --binary ./build/tokensaver
```

### Exact command lines

The [raw line replay](lines_replay.py) ran the same 12 commands on the
same 12 revisions as the preceding study. Its baseline is each native
command and its complete output. The earlier CLI study starts from
already filtered `tokensaver run` output. These percentages have different
denominators.

| Calls | Direct tokens | CLI lines tokens | Reduction | Median | Smaller | Saved ≥90% |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| All 144 | 816,206 | 118,180 | 85.52% | 80.37% | 108/144 | 65/144 |
| 132 repeats only | 751,523 | 64,946 | 91.36% | 89.23% | 101/132 | 65/132 |

The [recording](lines-replay.json) counts shell command strings and
responses with `o200k_base` and a fixed sample tag. Output alone fell
from 814,166 to 110,632 tokens (86.41%). Each command exited 0. The runner
checked the raw bytes against the earlier recording, reconstructed all
144 results independently and compared each with the direct output.
Recognized sensitive lines always arrived fresh, even with the same tag.

The `strings.` search contributed 415,344 direct tokens, over half the
total. Small Git diffs accounted for 34 of the 36 calls that did not
shrink. The study measures the text a client can exchange using the
[CLI protocol](../docs/commands.md#recheck-unfiltered-output). Clients
must keep prior text and verify changes locally. Sending the full decoded
body to a model would lose the savings. No model ran in this replay.
It cannot establish task accuracy, usage fees or whole-session savings.

```sh
python3 -B benchmarks/lines_replay.py --binary ./build/tokensaver
```

## Rechecking unchanged evidence

We ran [this replay](view_replay.py) through a real stdio server with
`--inspect --no-cache`. For each of 30 Python standard-library modules,
we read the first 120 lines, then repeated the same request. In the edit
scenario we changed line 60 of **each** temporary file halfway through.
All 840 conditional results reconstructed the same numbered text as an
independent read of the current file. The client retained the last body
and tag for each file. A stale marker would fail the replay.

| Reads per file | Regular → conditional tokens | Reduction | Response text alone | Calls saving ≥90% |
| --- | ---: | ---: | ---: | ---: |
| 1 | 38,595 → 39,671 | −2.79% | −2.52% | 0/30 |
| 2, unchanged | 77,190 → 41,496 | 46.24% | 48.62% | 30/60 |
| 5, unchanged | 192,975 → 46,971 | 75.66% | 79.31% | 120/150 |
| 10, unchanged | 385,950 → 56,096 | 85.47% | 89.53% | 270/300 |
| 10, one edit each | 386,640 → 95,016 | 75.43% | 79.30% | 240/300 |

The [recording](view-replay.json) counts compact JSON tool arguments plus
response text with `o200k_base`, including the initial read and each supplied
tag. Tag lengths in tokens vary slightly with the temporary root. No model
ran. The table excludes protocol framing and agent context. It measures
repeated requests under controlled conditions, without estimating how often
agents actually repeat reads. A one-off read costs more with a tag.

```sh
python3 -B benchmarks/view_replay.py --binary ./build/tokensaver
```

## Rechecking changed results

The [delta replay](delta_replay.py) compared ordinary stdio MCP calls
against [incremental results](../docs/reference.md#recheck-changed-results).
All 2,210 results reconstructed the exact same bytes as both the ordinary
read and an independent numbered source selection. This required a client
that retained the previous result, applied edits and checked the revision.

| Scenario | Regular → delta tokens | Reduction | Response text alone | Calls saving ≥90% |
| --- | ---: | ---: | ---: | ---: |
| First read | 32,453 → 33,563 | -3.42% | -3.12% | 0/30 |
| One changed line, 2 reads | 64,967 → 36,810 | 43.34% | 46.12% | 16/60 |
| One changed line, 5 reads | 162,948 → 46,548 | 71.43% | 75.66% | 64/150 |
| One changed line, 10 reads | 327,390 → 62,758 | 80.83% | 85.51% | 144/300 |
| One changed line, 20 reads | 658,590 → 95,370 | 85.52% | 90.43% | 302/600 |
| Slide two lines, 10 reads | 325,658 → 67,465 | 79.28% | 83.98% | 28/300 |
| Slide two and edit one, 10 reads | 328,317 → 71,751 | 78.15% | 82.77% | 9/300 |
| Replace half, 5 reads | 176,227 → 147,561 | 16.27% | 19.08% | 0/150 |
| Replace all, 5 reads | 179,329 → 188,809 | -5.29% | -2.92% | 0/150 |
| Three files, 2 batches | 32,924 → 18,334 | 44.31% | 47.37% | 8/20 |
| Three files, 5 batches | 82,496 → 22,853 | 72.30% | 77.07% | 32/50 |
| Three files, 10 batches | 165,522 → 30,372 | 81.65% | 86.98% | 73/100 |
| **All comparisons** | **2,536,821 → 822,194** | **67.59%** | **71.89%** | **676/2,210** |

Each scenario started with a full response. Single reads selected 100 lines
from each of 30 temporary Python 3.14 standard-library module copies. Sliding
windows moved forward two lines each time. Replacements used synthetic
comments before each repeat. Batches read the first 50 lines of three
modules together and changed one line in a rotating file on each repeat.
The [recording](delta-replay.json) counts compact JSON arguments and
response text with `o200k_base`, including tags. Long sequences contribute
more calls to the total. This mix tests the mechanism and its failure cases.
It excludes protocol framing, schemas and model sessions. It cannot estimate
adoption, answer quality or savings across ordinary agent tasks.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 -B benchmarks/delta_replay.py --binary ./build/tokensaver
```

## Finding callers in a specific file

We asked which functions call a particular name in one file. The
[offline replay](caller_replay.py) picked 200 evenly spaced file and name
pairs per corpus from sorted call-shaped text within functions. The corpus
contains internal production Go files at `3156439` and top-level Python
3.14.10 standard library modules. A name may be a false positive. This is
a source selection check, not a test of runtime resolution.

The grader independently uses the Go and Python syntax trees. It checks
every literal hit line and its innermost named function, including comments
and strings that match. It validates source positions and excerpt content.
We corrected the grader to accept the trailing empty quote produced for
a full file ending in LF and measured both versions again. One sensitive
file was refused on the final run. All 399 returned drafts passed.

| Automatic selection | Complete | Smaller | ≥90% saved | Tokens with fallbacks | Reduction |
| --- | ---: | ---: | ---: | ---: | ---: |
| Before | 136/400 | 7 | 6 | 3,278,231 | 0.75% |
| Caller excerpts, ordinary limits | 366/400 | 354 | 127 | 782,980 | 76.29% |
| Larger single-question budget | 399/400 | 387 | 127 | 419,830 | 87.29% |
| Final, skip unrelated class bodies | 399/400 | 387 | 128 | 414,078 | 87.46% |

The [recording](caller-replay.json) uses `o200k_base` and compares against
3,302,893 tokens for whole files plus questions. It charges every draft and
error, adding a full read for a refusal or incomplete draft. The final Go
reduction was 65.31% and Python was 91.08%. Searching directly can be cheaper.
This replay excludes model overhead and does not estimate general task coverage.

### Four live caller questions

We checked ordered caller names in public Go and Python library files with
[lean native controls](#how-much-comes-from-the-client-setup) and standalone
prepared prompts. Each client ran one pair in each order at low effort.
The [nine sessions](caller-sessions.json) include the first TextWrapper
attempt and one repeat with the shorter prompt. The repeat reuses the
original control. All prepared answers passed. Sonnet missed the native
`copystat` check. All session costs include the model answer.

| Client and target | Native | Prepared | Saved including cache |
| --- | ---: | ---: | ---: |
| Codex Luna, genSplit | 12,460 | 6,309 | 49.37% |
| Claude Sonnet, copystat | 13,202 | 3,655 | 72.31% |
| Codex Luna, TextWrapper | 12,463 | 6,037 | 51.56% |
| Claude Sonnet, DecodeLastRuneInString | 13,066 | 1,765 | 86.49% |
| Combined | 51,191 | 17,766 | 65.29% |
| Combined excluding cache reads | 18,809 | 13,542 | 28.00% |

The initial TextWrapper prompt included the full class. It cost 9,286
tokens and passed. The initial four pairs saved 58.95% including cache
reads and used 11.73% more excluding them. The repeat shortened the
prompt from 17,193 to 2,538 bytes and recorded 4,224 cache reads versus
zero previously. These are development results on four questions.
They cannot separate the impact of tool availability, caching, selection
and instructions. They do not measure MCP adoption.

Run from a checkout with the pinned revision in its history. Both commands
are local by default. Add `--run claude` or `--run codex` to the second
to spend quota on four sessions per client.

```sh
python3 -B benchmarks/caller_replay.py --binary ./build/tokensaver
python3 -B benchmarks/caller_sessions.py --binary ./build/tokensaver
```

## When a helper question names the file

The [same-module replay](#local-replay-of-helper-questions) now also asks
about each function **in its source file**. An independent Python AST
check requires the entry and each expected helper through three levels.
It checks line numbers and source text, including decorators. Each question
was chosen because it needs at least one other module-level function.

| File-specific selection | Complete | Saved ≥90% | Tokens with fallback | Reduction |
| --- | ---: | ---: | ---: | ---: |
| Original declaration excerpts | 0/430 | 0 | 5,752,922 | −3.37% |
| Include same-file helpers | 426/430 | 188 | 751,267 | 86.50% |

The [before and after runs](named-selection.json) used the same 86 modules
and 5,565,303 full-file prompt tokens. The first run missed required code
in 426 excerpts. We charged for those drafts and a full reread each time.
Both runs include three budget refusals and one sensitive-data refusal at
full cost. Median savings reached 88.06%. These are prompt-size measurements.

### Live file-specific questions

We included a filename in both arms of the three standard-library questions.
The [six sessions](named-sessions.json) used native tools and fresh sessions
with identical fixtures, questions and answer checks within each pair.

| Task | Client | Native → prepared | Reduction | Tool calls | Exact answer |
| --- | --- | ---: | ---: | ---: | --- |
| Go pattern matching | Codex Luna | 65,133 → 92,933 | −42.68% | 2 → 3 | Both passed |
| Python diff ranges | Claude Sonnet | 25,878 → 10,850 | 58.07% | 4 → 0 | Prepared passed |
| Python URL parsing | OpenCode DeepSeek V4.1 Flash Free | 18,940 → 6,114 | 67.72% | 3 → 0 | Both passed |

The first Go excerpt lacked the imports and the package-level error
declaration preceding the function. After keeping that short header,
[a single prepared rerun](named-header-repeat.json) passed with one tool
call and 47,248 tokens, 27.46% below the original native control. The
rerun cannot separate the effect of the header from ordinary variation.
The paired totals retain the first result. OpenCode reported zero cost
and separate reasoning usage. Its totals remain separate throughout.

```sh
python3 -B benchmarks/related_replay.py --mode named
python3 -B benchmarks/related.py --stdlib --named
```

The second command validates the prepared fixtures offline. Add `--run`
to use live subscriptions and the checked free model. Add `--case patterns
--prepared-only` to that live command to repeat only the Codex draft.

## Documentation and manifest lookup

These offline replays measure **source prompts**, including the question.
They compare against sending the entire file and question once, using
`o200k_base`. No agent ran in these replays. Native search may already
return a smaller excerpt. A rejected request is charged one full read.
An incomplete draft costs both the draft and the full read.

### Markdown sections

Try `tokensaver brief --auto --task "Explain README.md#desktop"`.
Use `guide.md#linux/setup` when two sections share the same heading.
Parent names must be provided in the question. The tool will not guess
which section you meant.

| Documentation | Complete | Complete and smaller | Saved ≥90% | Full → prepared tokens | Aggregate saved | Median saved |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Go 1.27.5, bare titles | 103/160 | 97 | 57 | 1,552,133 → 857,073 | 44.78% | 78.74% |
| Same headings with parents where needed | 158/160 | 152 | 112 | 1,552,378 → 76,572 | 95.07% | 97.67% |
| Go MCP SDK v1.9.1, bare titles | 124/160 | 117 | 57 | 901,905 → 383,913 | 57.43% | 85.24% |

The [replay](sections.py) samples 160 evenly spaced headings in sorted
Markdown files from each source tree. It checks the selected line numbers,
quoted section text and question against an independent CommonMark parser.
It includes child headings through the next heading of equal or higher rank.
Both Go runs cover the same 18 documents. The second supplies the shortest
unique parent path for 55 repeated titles. One long Go test document with
many repeated headings weighs heavily in this sample. Two sections still
exceeded the budget. The SDK sample covers 27 documents with no repeated
titles in the sampled queries. Seven requests exceeded the budget and 29
hit the sensitive-data guard in two documents. The entire file is checked
before section selection. We kept all refusals in the denominator.

### Mixed JSON fields

We asked “What are version and engines.node in package.json?” for all
123 of 185 visible manifests under the local npm 12.2.2 installation
with both fields present as strings. Previously only the nested field
appeared in the draft. The [manifest replay](manifest_questions.py) checks
both pointer names and values against Python's JSON decoder.

| Selection | Both values present | Complete and smaller | Saved ≥90% | Tokens including fallback | Aggregate saved |
| --- | ---: | ---: | ---: | ---: | ---: |
| Earlier dotted selection | 0/123 | 0 | 0 | 77,187 | −10.16% |
| Include both fields | 123/123 | 123 | 12 | 9,579 | 86.33% |
| Share a single filename and pointer map | 123/123 | 123 | 26 | 8,219 | 88.27% |

The full prompts totaled 70,068 tokens. All three rows use the same
manifests, each in an isolated directory. This tests a single question
pattern on many configurations. [Recorded results](lookup-results.json)
include input fingerprints and the intermediate runs.

Run from the project root with a built binary and the Python packages in
[requirements.txt](requirements.txt). Set the last path to the local npm
installation if it differs.

```sh
python3 -B benchmarks/sections.py --root "$(go env GOROOT)" --json
python3 -B benchmarks/sections.py --root "$(go env GOROOT)" --qualified --json
python3 -B benchmarks/sections.py --root "$(go env GOMODCACHE)/github.com/modelcontextprotocol/go-sdk@v1.9.1" --json
python3 -B benchmarks/manifest_questions.py --root /usr/lib/node_modules/npm
```

### Two exact JSON lookups in one MCP call

For the same 123 manifests, we asked for `/version` and `/engines/node`
directly. The [replay](json_replay.py) checks every value and its position
against Python, `jq`, the CLI and individual MCP lookups. All 123 matched.
The [results](json-replay.json) count `o200k_base` tokens.

| Baseline | Before | Combined | Saved | Cases saving ≥90% |
| --- | ---: | ---: | ---: | ---: |
| Full file contents | 68,592 | 2,684 | 96.09% | 122/123 |
| `jq -c '[.version,.engines.node]'` output | 2,684 | 2,684 | 0% | 0/123 |
| Two single-pointer MCP results | 2,766 | 2,684 | 2.96% | 0/123 |
| Two MCP calls, including arguments and results | 6,702 | 5,267 | 21.41% | 0/123 |

The combined call reduced argument and result tokens on every manifest.
These numbers cover known paths and fields. They exclude tool definitions,
transport envelopes, reasoning, prompts and answers. They cannot establish
whole-session savings or how often agents know the right pointers.

Run with `jq` on PATH and the same npm directory as above.

```sh
python3 -B benchmarks/json_replay.py --binary ./build/tokensaver --root /usr/lib/node_modules/npm
```

### Fresh agent sessions on documentation and manifests

We also sent three specific questions through the installed clients on
December 29, 2026. For each question, both arms had the same local source,
native read tools and output format. Only the prepared arm included the
output of `brief --auto --agent`. The Markdown questions already supplied
the heading key in both arms. All six answers matched the required values.

| Question | Agent | Native → prepared tokens | Reduction | Model tool calls |
| --- | --- | ---: | ---: | ---: |
| Three ARM64 flag positions in the Go ABI document | Codex | 42,502 → 21,353 | 49.76% | 1 → 0 |
| Version and supported Node range for npm itself | Claude Code | 15,796 → 5,837 | 63.05% | 1 → 0 |
| Two specification dates in the MCP SDK README | OpenCode | 13,423 → 4,270 | 68.19% | 2 → 0 |

These are single observations. Even with zero model tool calls, each
prepared session still includes the client's startup instructions and
the answer. Codex and Claude together used 58,298 → 27,190 tokens
(53.36% less), or 16,752 → 3,965 excluding cache reads (76.33% less).
OpenCode includes separately reported reasoning and cache reads in its
total. [Usage records](lookup_sessions.json) and the
[runner](lookup_sessions.py) use the same models and effort settings as
the [helper lookup comparison](#fresh-standard-library-tasks).

Run `python3 -B benchmarks/lookup_sessions.py` to check the prompts locally.
Add `--run` to start six sessions and consume quota. The runner expects
the Go toolchain, cached SDK and npm versions above. Set `--npm PATH` for
a different local npm package directory.

### Rejected change to agent instructions

A separate [24-session rerun](prompt-reuse.json) used the existing
[workflow controls](#automatic-task-selection). We labeled complete files,
repeat markers and exact values, asked the model to answer directly from
the evidence, and added guidance on tracing conditions. All 24 prepared
sessions used fewer total tokens than their historical native controls.
The total fell from 999,563 to 330,160 (66.97%). Tool calls fell from
46 to one. Excluding cache reads gives 194,117 → 110,902 tokens.

**We rejected that wording.** Only 21 prepared answers passed compared
with 23 for the previous draft instructions. Tasks 2 and 23 had passed
both ways before this run. Task 13 remained ambiguous. The logs preserve
grades and usage, so they cannot distinguish reasoning from formatting
failures. Cache warmth and model variability also affect repeat runs.
Use `python3 -B benchmarks/workflows.py --recorded reuse` to check the
recorded comparison. It reuses controls and is excluded from the pooled
single-question results.

## Helper lookup

### Fresh standard-library tasks

On December 29, 2026, we compared `brief --auto --agent` with the same
question in a fresh CLI session with native read tools. No MCP server was
loaded. Each question named one function, with no file path. The agent had
to trace the implementation, return three results and identify two helpers.
We checked the results with local Go 1.27.5 and Python 3.14.10 probes and
checked the helper names in source. The prepared prompts included the
question and selected code. The model could read more in either arm.

| Library task | Client | Native → prepared tokens | Reduction | Native → prepared tools | Exact answer |
| --- | --- | ---: | ---: | ---: | --- |
| Go filepath pattern matching | Codex | 66,199 → 22,637 | 65.80% | 2 → 0 | Both passed |
| Python unified diff ranges | Claude Code | 20,748 → 10,817 | 47.86% | 3 → 0 | Prepared passed |
| Python URL brackets | OpenCode | 27,049 → 5,881 | 78.26% | 2 → 0 | Both passed |

[Recorded pairs](related-stdlib.json) include input, cache reads and output.
Codex and Claude together used 86,947 → 33,454 tokens (61.52% less).
**Removing cache reads reverses that result** to 7,874 → 8,455 (7.38% more).
The Claude draft included three methods for computing matching blocks and
opcodes in addition to the requested formatting logic. Inspect a large
draft before sending it. Use `--related NAME --depth 1` if you only need
direct helpers.

OpenCode counts separately reported reasoning in addition to input and
output. The harness did not separate its cache reads. Keep these totals
separate. None of these percentages measures money saved. The sample
covers three specific questions, with one pair per client.

### Development runs on small projects

Each synthetic fixture has five files. In the [initial pairs](related.json),
`brief --related` selected declarations by name. The [repeats](related-repeat.json)
added short imports and exports, labeled complete files and asked the
agent to reuse supplied code. We changed the presentation and selection
together, so we cannot isolate the effect of one change. Only the prepared
side was repeated. Each repeat reuses its original control.

| Task | Client | Native | Initial | Revised | Tool calls in order |
| --- | --- | ---: | ---: | ---: | --- |
| Python order state | Codex | 106,300 | 42,791 | 21,178 | 4 / 1 / 0 |
| JavaScript redirects | Claude Code | 25,549 | 6,339 | 6,400 | 7 / 0 / 0 |
| PHP retry policy | OpenCode | 16,629 | 13,381 | 4,248 | 7 / 6 / 0 |
| Go storage tiers | OpenCode | 12,156 | 13,592 | 4,142 | 6 / 6 / 0 |

The initial Go draft **increased usage by 11.81%**. Both OpenCode runs
reopened all five files. Across those two tasks the initial prompts saved
6.29% and revised prompts saved 70.85%. Across Codex and Claude the initial
prompts saved 62.74% and revised prompts saved 79.08%. Excluding cache reads
the latter clients used 6,144 native, 13,062 initial and 12,673 revised
tokens. Cache warmth differed even between first turns.

Two native answers passed, both on OpenCode. All eight prepared answers
passed. The check compares five space-separated values after cleaning the
response. A formatting error can fail the check. We did not retain answers,
so these failures cannot establish that the native reasoning was wrong.

### Local replay of helper questions

The [offline replay](related_replay.py) checked 430 public functions in
86 top-level Python 3.14.10 standard-library modules. Each module formed
its own project. The independent Python AST check follows calls by plain
name to other module-level functions to depth three. It requires all
expected bodies, including decorators. It does not verify runtime targets,
import resolution, methods or model answers.

| CLI mode | Complete and smaller | Saved at least 90% | Prompt tokens including fallback | Aggregate savings | Median |
| --- | ---: | ---: | ---: | ---: | ---: |
| `--auto` | 427/430 | 198/430 | 746,084 | 86.59% | 88.40% |
| `--related` | 427/430 | 201/430 | 739,252 | 86.71% | 88.70% |

The [replay results](related-selection.json) use `o200k_base` and compare
with one full module plus the question each time (5,564,198 tokens).
All three budget errors in each mode count as full reads. An incomplete
draft would count as both the draft and a full read. During tuning, a
24,000-character, 600-line cap covered 410 tasks and saved 82.86%. The
new 48,000-character, 1,200-line ceiling lets the CLI return larger
complete selections. Explicit limits still win. The full-module baseline
can be much larger than a targeted search. The replay measures source
prompt size only and includes the examples used for tuning.

### Sharing helpers across questions

When several questions request helpers in one `brief --auto`, the search
starts from all named functions together. Each name is expanded once,
at its shortest distance from any entry point. Every entry must resolve.
The shared section is labeled with the question numbers. For example,
in a project with both functions, try

```sh
tokensaver brief --auto --task "Explain placeOrder and its helpers" \
  --task "Explain cancelOrder and its helpers"
```

We paired adjacent function names alphabetically within each Python module,
dropping an unpaired last name. This left 193 pairs in 67 modules. Both
binaries received each pair as one prompt with the same 48,000-character
and 1,200-line limits. Both questions had to retain their full expected
bodies. The baseline sends each module **once** per pair, plus the two
questions (2,551,348 tokens).

| [Grouped replay](related-pairs.json) | Complete pairs | Complete and smaller | Tokens with fallback | Saved vs full module |
| --- | ---: | ---: | ---: | ---: |
| Before sharing | 184 | 163 | 730,036 | 71.39% |
| Shared lookup | 188 | 184 | 585,440 | 77.05% |

Sharing reduced tokens by 19.81% against the earlier grouped implementation.
Five pairs exceeded the budget and four complete drafts were at least as
large as the full-module baseline. Only 39 pairs saved at least 90%.
This checks source coverage and size. It does not test model accuracy.

### Reproduce helper lookup

Run from the repository root after building. The small examples need Go,
Python, Node and PHP. The replay uses the Python dependencies in
[requirements.txt](requirements.txt). Local library versions affect the
fixtures. The records include hashes so that comparisons can be checked.

```sh
python3 -B benchmarks/related.py
python3 -B benchmarks/related.py --stdlib
python3 -B benchmarks/related_replay.py
python3 -B benchmarks/related_replay.py --mode pairs
```

The first two commands prepare and check prompts locally. Add `--run`
to one of them to contact the configured models and consume quota, or
`--run --prepared-only` to skip controls. The recorded sessions used
Codex `gpt-6-luna` at medium effort, Claude Code Sonnet at low effort and
`opencode/deepseek-v4.1-flash-free`. The [harness](related.py) checks the
free model catalog before running OpenCode and requires zero reported cost.

## Two-file edits

On December 29, 2026, we compared native file editing with
[`tokensaver patch`](../docs/reference.md#prepare-a-reviewable-patch).
In each pair the agent saw the same change request naming two targets.
The native client read and edited the temporary project. The proposal
client received a locally prepared prompt with the two complete files,
read access and instructions to reply with exact replacements. The
[harness](edits.py) used TokenSaver to render the proposal and Git to
check and apply it to the fixture. The CLI itself never applies edits.

### First paired runs

| Task | Client | Native tokens | Proposal tokens | Reduction | Behavior checks |
| --- | --- | ---: | ---: | ---: | --- |
| Python free shipping boundary and cart balance | Codex | 64,296 | 21,310 | 66.86% | Both passed |
| JavaScript delay defaults and units | Claude | 20,232 | 13,011 | 35.69% | Both passed |
| Python Unicode label matching | Claude | 20,372 | 6,448 | 68.35% | Both passed |
| PHP pagination | Codex | 86,521 | 21,438 | 75.22% | Both passed |
| **Codex and Claude total** | | **191,421** | **62,207** | **67.50%** | **8/8** |
| Python free shipping boundary and cart balance | OpenCode | 19,471 | 4,524 | 76.77% | Both passed |
| JavaScript delay defaults and units | OpenCode | 20,416 | 18,484 | 9.46% | Both passed |
| Python Unicode label matching | OpenCode | 20,236 | 9,344 | 53.82% | Both passed |
| PHP pagination | OpenCode | 24,676 | 4,742 | 80.78% | Both passed |
| **OpenCode total** | | **84,799** | **37,094** | **56.26%** | **8/8** |

[Codex and Claude records](edits.json) count all reported input including
cache reads, plus output. Removing cache reads gives 33,031 → 17,917
(45.76% less). Model tool calls fell from 13 to 1. Codex CLI 0.169.0 used
`gpt-6-luna` at medium effort. Claude Code 2.1.341 used Sonnet at low effort.
[OpenCode records](edits-opencode.json) sum input including cache, output
and separately reported reasoning across steps. Its tool calls fell from
24 to 5. OpenCode 2.4.6 used only `opencode/deepseek-v4.1-flash-free`.
All runs reported zero cost for that model. A temporary catalog lookup
failed after two pairs. We verified the model listing before resuming
the two remaining pairs.

### Repeat reads

In the first OpenCode proposal for JavaScript, the model called read
three times and used 4,829 reasoning tokens. We changed the draft to
label full files explicitly and encourage reuse while allowing missing
context to be read. A [second proposal run](edits-reuse.json) on the
same four OpenCode tasks passed all four checks with zero model tool
calls. It used 21,399 tokens (74.77% below the original native total).
This was a tuning run using the original controls. Timing, reasoning
length and model variability could account for some of the difference.
The first table uses the earlier prompts on all three clients.

### What was tested

The two versions started with identical file digests. The scripts rotate
which arm goes first. The harness checks that the original fails and
that the reference solution passes. It runs the same separate behavior
tests on each resulting project using a read-only mount and isolated
network namespace. These tests and local patch generation do not use
model tokens. The cases cover boundaries, precision, exception behavior
and compatibility on small generated examples. They do not measure
discovery of unknown files, iterative test repair, or the effort of
reviewing a patch. A passing example cannot establish correctness on
unseen inputs. There was one observation per arm.

To reproduce, build the CLI and use Linux with Bubblewrap, Git, Python,
PHP and Node.js. The isolated runtime expects interpreters under
`/usr/bin` and libraries under `/usr/lib`. Run
`python3 -B benchmarks/edits.py` for offline checks. Add `--run` to use
eight Codex and Claude sessions or `--run --opencode` for eight free
OpenCode sessions. `--prepared-only` selects just the proposal arm.
Live runs send synthetic code to the selected provider and consume quota.
Native runs give the agent permission to edit the temporary project.

## Six-file migration

After the two-file tests, the free OpenCode model tackled a new Python
schema migration. It had to move a job timeout from seconds to milliseconds
internally and keep API, storage, CLI, scheduling and expiration behavior
compatible. The independent harness checked default, disabled, boundary and
large integer cases. The task named all six modules. Both the native edits
and the two proposals passed.

| Run | Input incl. cache | Output | Reasoning | Total | Model tool calls |
| --- | ---: | ---: | ---: | ---: | ---: |
| Native editing | 31,088 | 1,150 | 4,174 | 36,412 | 14 |
| First proposal | 16,849 | 707 | 5,084 | 22,640 | 7 |
| Revised proposal only | 4,165 | 373 | 3,524 | 8,062 | 0 |

The [initial pair](edits-migration.json) saved **37.82%**. Despite the
complete-file labels, the agent listed files and reopened every target.
We then asked explicitly to reuse the supplied targets without reopening
them, while allowing reads for missing context. This instruction only
applies to full-file prompts. The [repeat](edits-migration-repeat.json)
used **77.86% fewer tokens** than the original native run. It reuses
the control and tests a revised prompt on a known task. This small
comparison cannot isolate the effect of the wording or predict a typical
editing session. No comparison here reached 90%.

Use `python3 -B benchmarks/edits.py --case migration` for an offline check.
Add `--run --opencode` for the current prompt and a fresh native control,
or include `--prepared-only` for just the proposal. The free model check
must succeed first. The CLI now generates the revised prompt.

## How often did automatic drafts help?

The `with_named` group in [session_summary.py](session_summary.py) includes
39 Codex and Claude pairs across several versions, including both
[file-specific pairs](#live-file-specific-questions). Counting cache reads,
**1,539,450 → 663,975** tokens is **56.87% less** overall. Excluding cache
reads gives 260,738 → 143,341, down 45.02%. The median saving was 57.54%.
Model tool calls fell from 78 to 9. Native answers passed 33 checks,
prepared answers passed 38, and no previously passing case failed.

36 pairs were cheaper. In 35 of 39 (89.74%) the prepared answer also
passed. Both answers passed in 30 cheaper pairs. **Zero pairs saved 90%.**
This sample contains related questions, including variants on the same
fixtures. It cannot estimate coverage across all coding work.

[Session budgets](session_budget.py) use the [41-pair sample](#comparing-two-implementations).
They compare each native total with the
lowest recorded prepared session using zero model tools on that client.
Those observations were 20,939 tokens for Codex and 5,837 for Claude.
Every pair would need a smaller total than that client's observed minimum
to save 90%. The minimum includes the prompt and answer. It measures
neither startup alone nor a theoretical minimum. Reproduce the calculation
offline with `python3 -B benchmarks/session_budget.py`.

The `expanded` result in [session_summary.py](session_summary.py) combines
the original 33 pairs below with the four new Codex and Claude pairs for
[helper navigation](#fresh-standard-library-tasks) and
[document and JSON lookup](#fresh-agent-sessions-on-documentation-and-manifests).
Each pair uses a separate native control. We exclude the rejected wording
experiment and OpenCode, whose cache and reasoning accounting differs.

| 37 recorded comparisons | Result |
| --- | ---: |
| Fewer tokens | 35/37 |
| Fewer tokens and prepared answer passed | 34/37 |
| Fewer tokens and both answers passed | 30/37 |
| Native → prepared answers passing | 32 → 36 |
| Model tool calls | 72 → 6 |
| Total tokens including cache reads | 1,448,439 → 560,192 (61.32% less) |
| Total tokens excluding cache reads | 254,735 → 123,111 (51.67% less) |
| Pairs saving at least 90% | 0/37 |

In the 31 pairs with **zero model tool calls on the prepared side**,
the whole-session reduction was 65.43%. These include one local draft
command per question, agent startup instructions and model output. The
subset describes an observed outcome. It cannot predict whether a future
question will need extra reads. These are selected short, read-only tasks
and proposals across several prompt versions. They cannot establish
coverage of all coding work.

### Original 33 pairs

Run `python3 -B benchmarks/session_summary.py` to check the recorded pairs
without any model calls. This historical sample pools the final
[24 workflow comparisons](#automatic-task-selection), [four standard-library
questions](#four-single-question-cli-comparisons) and [five diagnosis and
configuration tasks](#runtime-diagnosis-and-configuration). Each side of
each pair had one fresh CLI session, the same task, fixture and model, and
access to native read tools. The prepared side also ran one local command.
We exclude grouped prompts, manual file selection, earlier tuning attempts
and direct MCP tests because they measure different workflows.

| Client | Pairs | Fewer tokens | Fewer and draft passed | Fewer and both passed | Native → prepared tokens | Reduction |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Codex | 16 | 15 | 15 | 14 | 953,851 → 359,395 | 62.32% |
| Claude Code | 17 | 16 | 15 | 13 | 349,343 → 140,153 | 59.88% |
| Total | 33 | 31 | 30 | 27 | 1,303,194 → 499,548 | 61.67% |

The median pair saved **57.54%**. None saved 90%. Removing cache reads
from both totals gives 230,109 → 110,691 tokens (51.90% less). Model tool
calls fell from 65 to 6. Native answers passed 29/33 checks and prepared
answers passed 32/33. One answer failed both ways. No native pass turned
into a failure in these final pairs, though that happened during tuning.

These counts describe a convenience sample of short tasks, including
tasks we tuned on. The studies used different prompts and reasoning
settings. Each client sends its own instructions even when no tools run.
This is neither a controlled evaluation of one release nor an estimate of
the fraction of everyday work covered. It excludes interactive edits,
long-running sessions, desktop clients and OpenCode.

## Runtime diagnosis and configuration

On December 29, 2026, we ran five single-question comparisons. The prepared
side used `brief --auto` and added `--follow-locations` for the four runtime
failures. All five prepared answers passed with fewer tokens. The median
reduction was **66.61%**. No pair reached 90%.

| Task | Client | Native tokens | Prepared tokens | Native / prepared checks |
| --- | --- | ---: | ---: | --- |
| Python exact fit | Codex | 63,965 | 21,166 | Pass / pass |
| JavaScript pagination | Claude | 19,266 | 6,433 | Pass / pass |
| Python percentage | Claude | 18,865 | 6,226 | Fail / pass |
| JavaScript delay | Codex | 63,663 | 21,321 | Pass / pass |
| Five JSON queues | Claude | 12,062 | 6,121 | Pass / pass |
| **Total** | | **177,821** | **61,267** | **4/5 · 5/5** |

Whole sessions used **65.55% fewer tokens**, counting all reported input
and output. Removing cache reads gives 16,503 → 14,558 (**11.79% less**),
including Claude cache writes. Neither measure predicts subscription cost.
Native sessions used 13 model tool calls. The prepared sessions used zero,
plus one local draft preparation per session. Even with zero model tool
calls, client context, the prompt and the response remain.

The [runner](diagnosis.py) generates small programs, verifies the reference
repair on three examples each, executes the broken program and normalizes
the project prefix in its stack trace. Only `run.log` is named in the
question. We also reused the configuration task from [repairs](repairs.py).
Earlier automatic selection included only the endpoints of the file range.
The new check requires all five values in order. Code answers must match
the two reference lines after removing fences and surrounding whitespace.
An equivalent formulation can fail. No model output was executed.

Both sides received the same task and read tools via fresh CLI sessions
without MCP. We alternated which side ran first across each client's
comparisons. See [session measurements](diagnosis.json) for the exact order,
model settings and fixture digests. Codex CLI 0.169.0 used `gpt-6-luna` at
medium effort. Claude Code 2.1.341 used `sonnet` at low effort. Each pair ran
once. These synthetic cases do not measure real-world workload coverage,
repo-wide edits or the reliability of arbitrary stack traces.

After building, run `python3 -B benchmarks/diagnosis.py` with Node.js installed
to check fixtures and drafts offline. Adding `--run` sends the synthetic
examples to the logged-in clients and consumes quota for ten sessions.

## Named source questions

We measured two different costs on December 29, 2026. A local replay
counts text sent in the user prompt. A separate set of paired CLI runs
counts client context, cached input, tool turns and model output.

### Four single-question CLI comparisons

Each run had one unmodified file from the installed Go 1.27.5 standard
library in a temporary project. We asked for specific facts about actual
implementations. The native side could use read tools. The prepared side
had the same tools and received a `brief --auto` draft. Each question ran
once per side, with alternating arm order. Both sides used stdin without
MCP. Codex CLI 0.169.0 ran `gpt-6-luna` at medium effort and Claude Code
2.1.341 ran `sonnet` at low effort.

| Question | Client | Native tokens | Prepared tokens | Passed |
| --- | --- | ---: | ---: | --- |
| Non-ASCII handling in Fields | Codex | 43,597 | 21,446 | Both |
| FieldPos units and bounds | Claude | 12,760 | 6,092 | Both |
| Sentinel errors in WalkDir | Codex | 42,633 | 21,221 | Both |
| DecodeRune and decodeRuneSlow sizes | Claude | 26,820 | 6,842 | Both |
| **Total** | | **125,810** | **55,601** | **8/8** |

Whole-session consumption fell **55.81%**. All four prepared runs skipped
model tool calls. Native runs used six in total. These are short factual
questions with exact answers. They do not establish parity on edits, hard
debugging, unfamiliar languages or open-ended tasks. See the
[runner](stdlib_questions.py) and [per-session measurements](stdlib_questions.json).
Use `python3 -B benchmarks/stdlib_questions.py` to check preparation locally.
Adding `--run` sends the questions and local standard-library excerpts
through the logged-in clients and consumes quota for eight sessions.

### Local replay of 746 function questions

We used production Go files under `internal/` at revision
`315643960648397cba7511483e8df44add98eeef`. The [enumerator](source/main.go)
uses the Go parser independently of the TokenSaver index. It found 747
named functions and methods across 128 files with declarations. Asking
once per file and name gave 746 questions, including one with multiple
declarations. They all use the same template asking for an explanation of
the named function in a specific file.

| Metric | Previous selector | Current selector |
| --- | ---: | ---: |
| Drafts within the default limits | 491/746 | 746/746 |
| Fewer tokens than full-file prompt | 123/746 | 728/746 |
| At least 90% fewer tokens | 51/746 | 273/746 |
| Total prompt tokens | 1,645,136 | 235,158 |
| Reduction from 1,792,699 tokens | 8.23% | 86.88% |
| Median reduction per question | 0% | 86.74% |

The [replay](source_questions.py) records [selection totals](source_selection.json)
by counting the original question and full
source separately using tiktoken 0.14.0 with `o200k_base`. It compares
that sum with the complete CLI draft including instructions and range
labels. A refused draft incurs the full baseline. The checker requires
each declaration and its attached Go documentation verbatim, all lines
containing the name including repeats, and accurate, ordered line ranges.
It does not grade a model answer. No model ran on this repository replay.
The older binary was built from the working tree before the selector
change. The revision above fixes the **input source**, not that binary.

For a checkout containing that revision, run `python3 -B benchmarks/source_questions.py`
after building the binary and installing the benchmark requirements.
Pass `--rev HEAD` to use a different snapshot. The result is specific to
looking up a named function in a named Go file. A targeted grep or an
existing index can be cheaper than this full-file baseline.

### Implementation questions without file hints

The [pathless replay](symbol_questions.py) groups the same 747 Go
declarations above by name alone, giving 695 questions. Each asks for an
implementation without a file hint. The grader checks every source line
of **every** matching function, including overloads and documentation,
at the original path and line number. The earlier reference view met
that check for 13 names out of 695. The new view met it for **665/695
(95.68%)**. The other 30 exceeded the default budget and produced no
partial draft. Median prompt size among returned drafts rose from 149
to 334 o200k_base tokens. This trades more initial text for complete
implementations. Follow-up reads and whole-session savings for this
change have not been measured.

Run `python3 -B benchmarks/symbol_questions.py` to reproduce the current
result on the same pinned input. No client or model runs. A complete
function can still depend on other code. This is an evidence check for
one question type in a Go repository.

### Codex startup experiment

In a separate exploratory run we tried Codex's experimental
`omit_skill_descriptions` setting on the four prepared groups from the
short-answer study below. Total usage rose from 135,515 to 164,328 tokens
and answers passing fell from 18/18 to 15/18. Tool usage varied between
runs. This small sample cannot isolate the effect of the setting. TokenSaver
does not enable it or change client settings.

## Grouped questions

On December 29, 2026, we compared **the same questions grouped both ways**.
The native agent gets the questions together and can use its read tools.
The prepared agent gets the same instructions and tools plus one
`brief --auto` draft containing local evidence. Both use stdin without MCP.
Grouping alone saves repeated client startup context, so starting a
separate native session per question would inflate this comparison.

The final short-answer run used `--one-line` with the same output contract
on both sides. All eight prepared groups used fewer tokens. Seven of eight
also passed every check. **None saved 90%.** Across these eight comparisons
we measured 537,092 → 163,963 whole-session tokens (69.47% less) and 44 → 2
model tool calls, plus eight local draft preparations. Cached input and
model output count toward both totals. These results measure short,
read-only questions and proposed edits on synthetic projects. They cannot
establish savings on open-ended work or coverage across agent sessions.

| Suite and client | Native | Prepared | Reduction | Passed native / prepared |
| --- | ---: | ---: | ---: | ---: |
| Workflows, Codex | 317,881 | 113,648 | 64.25% | 11/12 · 12/12 |
| Workflows, Claude | 139,984 | 21,208 | 84.85% | 8/12 · 11/12 |
| Checkout, Codex | 64,946 | 21,867 | 66.33% | 6/6 · 6/6 |
| Checkout, Claude | 14,281 | 7,240 | 49.30% | 6/6 · 6/6 |

The [runner](grouped.py) groups the original 24 questions into six sets of
four with disjoint file names. It keeps the same client assignments and
checks. Both clients also answered the same six questions on a separate
[checkout project](checkout.py) with shared source, settings and a test log.
The 36 graded answers represent 30 distinct questions. Codex CLI 0.169.0
used `gpt-6-luna` at medium effort and Claude Code 2.1.341 used `sonnet` at
low effort. The order of the two arms alternated. A failed preparation
falls back to native and cannot count as a fully successful group.

**Accuracy and variability.** The grader requires one numbered line per
answer. Extra lines or broken numbering fail the entire group. Within a
well-formed group each answer is checked independently. This measures
format compliance as well as correctness. In the short-answer run, an
extra explanation invalidated four native Claude answers. Prepared Claude
returned `422 ok` instead of `422 empty`. The wording “fallback string” can
refer to the default instead of the condition-specific result. We kept the
original expected answer. No passing native answer became a failure in
this run. Results changed between repetitions, including a Codex group that
reopened files and spent 70,526 tokens with evidence.

### Earlier grouped runs

The [56 completed sessions](grouped.json) include the full tuning history.
Some stages reuse a baseline or an unchanged client. Do not pool them as
independent trials. The checkout project was new for the first checkout
comparison. We then saw the formatting problem and repeated both suites
with explicit short-answer instructions. The latter comparison needs fresh
validation before generalizing.

| Offline stage | Change | Reduction | Passed native / prepared | Native passes lost |
| --- | --- | ---: | ---: | ---: |
| `low` | Low Codex effort | 81.65% | 21/24 · 22/24 | 2 |
| `verification` | Added verification guidance for Codex | 81.63% | 21/24 · 22/24 | 2 |
| `medium` | Reran both Codex arms at medium effort | 68.72% | 21/24 · 24/24 | 0 |
| `fresh` | Added a fresh-read reminder for Codex | 80.52% | 21/24 · 23/24 | 1 |
| `guard` | Added condition labels and reran both prepared clients | 69.38% | 21/24 · 22/24 | 1 |
| `final` | Removed reminder and labels, repeated the default grouped prompt | 74.35% | 21/24 · 18/24 | 3 |
| `checkout` | First checkout run, default grouped prompt | 63.04% | 11/12 · 6/12 | 5 |
| `lines` | Both arms rerun with one-line contract | 70.55% | 19/24 · 23/24 | 0 |
| `lines_checkout` | Same contract for checkout, both arms rerun | 63.26% | 12/12 · 12/12 | 0 |

In the default checkout run Claude included explanations and conflicting
totals. The strict grader rejected the entire prepared group. Keep grouped
questions opt-in. For work where one answer changes the next step, check
the result and regenerate context before proceeding.

### Reproduce the grouped runs

Run from the repository root. These checks stay offline.

```sh
python3 -B benchmarks/grouped.py --one-line
python3 -B benchmarks/grouped.py --suite checkout --one-line
python3 -B benchmarks/grouped.py --recorded lines
python3 -B benchmarks/grouped.py --recorded lines_checkout
```

To repeat the comparison using the installed CLIs and provider quota
(16 sessions), run the following after building `./build/tokensaver`.

```sh
runs=$(mktemp -d)
for suite in workflows checkout; do
  python3 -B benchmarks/grouped.py --suite "$suite" --one-line --run codex --effort medium > "$runs/$suite-codex.jsonl"
  python3 -B benchmarks/grouped.py --suite "$suite" --one-line --run claude --effort low > "$runs/$suite-claude.jsonl"
  python3 -B benchmarks/grouped.py --suite "$suite" --report "$runs/$suite-codex.jsonl" "$runs/$suite-claude.jsonl"
done
```

## Automatic task selection

On December 29, 2026, `brief --auto` prepared evidence for all 24 synthetic
tasks using only the question and local project. Total session usage fell
**61.72%**, with a median reduction of **53.85%** per pair. Of 24 pairs,
22 used fewer tokens, 21 used fewer tokens and passed with the draft, and
19 used fewer tokens with **both** answers passing. No pair saved 90%.

| Client | Native tokens | With draft | Reduction | Native passed | Draft passed | Model tool calls |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Codex CLI | 739,993 | 274,241 | 62.94% | 11/12 | 12/12 | 22 → 1 |
| Claude Code | 259,570 | 108,439 | 58.22% | 10/12 | 11/12 | 24 → 5 |
| Combined | 999,563 | 382,680 | 61.72% | 21/24 | 23/24 | 46 → 6 |

Tool counts exclude the 24 local draft preparations. Totals include output
and all reported input, including cache reads and Claude cache writes.
Cache reads fell from 805,446 to 310,564 tokens. Input excluding cache reads
fell from 190,573 to 70,775. Subscription charges cannot be inferred from
these totals.

| Task | Pairs | Fewer tokens | Fewer tokens and draft passed | Fewer tokens and both passed | Total reduction |
| --- | ---: | ---: | ---: | ---: | ---: |
| Test repair | 4 | 4 | 4 | 3 | 79.50% |
| Build diagnosis | 4 | 4 | 4 | 3 | 65.35% |
| Application logs | 2 | 1 | 1 | 1 | 30.68% |
| Diff review | 2 | 2 | 2 | 2 | 71.84% |
| Navigation | 2 | 2 | 1 | 1 | 50.01% |
| Refactoring | 2 | 1 | 1 | 1 | 37.69% |
| Configuration | 2 | 2 | 2 | 2 | 56.87% |
| Documentation | 2 | 2 | 2 | 2 | 47.06% |
| Implementation | 2 | 2 | 2 | 2 | 64.08% |
| Small files | 2 | 2 | 2 | 2 | 45.03% |

### Where it failed

- On task 8, Codex used 41,978 → 42,990 tokens to answer a log question.
  On task 14, Claude used 11,822 → 12,480 to find callers. All four answers passed.
- Both Claude runs failed task 13. The prepared answer gave `422 ok`
  instead of `422 empty` for a TypeScript branch. A shorter session can
  still lead to a wrong answer.
- Codex task 3 and Claude task 6 failed only in the native arm. No native
  pass became a failure in the final comparison. The pilot had three such
  regressions.

### How we measured

The [runner](workflows.py) splits [24 existing tasks](sessions.py) between
Codex CLI 0.169.0 (`gpt-6-luna`) and Claude Code 2.1.341 (`sonnet`), balanced
within each family. Each task runs on one client, at low effort, with fresh
fixtures and temporary profiles. Both sides receive the same read-only
question via stdin and have native tools available. The prepared side adds
local evidence. Neither side registers MCP tools. A preparation failure falls
back to the original prompt and cannot count as a successful saving. Checks
use short expected answers or test proposed arithmetic expressions on
multiple inputs. The tasks do not include applying patches or running a full
development cycle.

**These are tuning results.** Many prompts name files explicitly, and some
fixtures contain repetitive text. We reused the same questions and native
baselines while tuning. The [recorded measurements](workflows.json) retain
all 96 sessions. The pilot alternated run order and saved 64.49% but passed
only 20/24 prepared tasks. Six additional diagnostic pairs were exploratory
and excluded from scores. Selecting whole declarations and adding verification
guidance yielded 21/24 prepared passes and 54.45% savings on a complete
rerun of the prepared side. Claude sometimes added explanations where only
a return statement was requested. We restored shorter instructions for Claude
and repeated all 12 of its prepared tasks. The final comparison uses those
12 sessions, the unchanged 12 revised Codex sessions and the original 24
native sessions. A held-out study on diverse projects is still needed to
estimate real-world coverage, accuracy and savings.

### Reproduce the comparison

Run from the project root after building `./build/tokensaver`. These commands
check evidence selection locally and score saved measurements offline.

```sh
python3 -B benchmarks/workflows.py
python3 -B benchmarks/workflows.py --recorded pilot
python3 -B benchmarks/workflows.py --recorded revision
python3 -B benchmarks/workflows.py --recorded final
```

For a fresh comparison, the next commands use the logged-in CLIs and consume
provider quota for 48 sessions. The report requires both complete schedules.

```sh
runs=$(mktemp -d)
python3 -B benchmarks/workflows.py --run codex > "$runs/codex.jsonl"
python3 -B benchmarks/workflows.py --run claude > "$runs/claude.jsonl"
python3 -B benchmarks/workflows.py --report "$runs/codex.jsonl" "$runs/claude.jsonl"
```

## Preloading selected files

On December 28, 2026, we ran the [three repair and lookup tasks](#what-ran)
again with Codex CLI 0.169.0 (`gpt-6-luna`) and Claude Code 2.1.341 (`sonnet`).
There were 12 new sessions with low effort and no registered MCP tools.
Each client received either the task alone or the task with selected files
prepared by `tokensaver brief`. Both used stdin and allowed native tools.
The repair prompts asked the model to check its proposed change against
each failure. Totals include cache reads and output.

| Client | Task | Native | First prompt with evidence | Reduction | Correct native / prepared |
| --- | --- | ---: | ---: | ---: | --- |
| Codex | Go test failure | 77,932 | 49,022 | 37.1% | No / Yes |
| Codex | UTF-16 boundary | 64,564 | 22,482 | 65.2% | Yes / Yes |
| Codex | Five JSON files | 42,102 | 21,079 | 49.9% | Yes / Yes |
| **Codex total** | | **184,598** | **92,583** | **49.8%** | **2/3 vs 3/3** |
| Claude Code | Go test failure | 25,956 | 9,940 | 61.7% | Yes / Yes |
| Claude Code | UTF-16 boundary | 14,200 | 8,102 | 42.9% | Yes / Yes |
| Claude Code | Five JSON files | 11,902 | 6,117 | 48.6% | Yes / Yes |
| **Claude Code total** | | **52,058** | **24,159** | **53.6%** | **3/3 each** |

Across these [six pairs](brief.csv), totals fell from 236,656 to 116,742
tokens (50.7%). There were 11 agent tool calls on the native side and one
on the prepared side, plus six local prompt preparations. Codex requested
additional evidence on the Go test failure. Its native proposal changed
ring indexing and still failed both context tests when checked separately.
All accepted patches passed independent Go tests. `passed` scores the
repair or ordered values. `exact` also requires the requested response format.

| Client | Input excluding cache reads, native → prepared | Cache reads | Output | Time |
| --- | ---: | ---: | ---: | ---: |
| Codex | 21,166 → 25,599 | 162,858 → 66,495 | 574 → 489 | 30.95 → 25.01 s |
| Claude Code | 24,160 → 13,847 | 26,991 → 9,771 | 907 → 541 | 15.94 → 12.61 s |

Much of the reduction came from fewer replays of cached input. **Codex input
excluding cache reads increased 20.9%** and the CLI did not supply prices.
Its 24 and 371 reasoning tokens are included in output. Claude's reported
USD estimates fell from 0.108385 to 0.061763. These numbers do not establish
subscription savings. Timing includes preparation and excludes grading.

The harness already knew the task's file names and lookup key. It included
the source and test log for both repairs, grouping consecutive numbered Go
progress records on the larger log. For JSON it selected numbered lines
matching `dispatch_queue`. No reference answers were included. There is
one sample per condition. This tests selecting evidence up front, including
the benefit of avoiding tool turns. It does not measure MCP performance,
the effect of installing rules, or tasks requiring repository discovery.
The earlier MCP study used different prompts and fresh baselines.

Run the offline checks first. The last two commands use logged-in clients
and send selected project content to the providers. They consume quota.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 -B benchmarks/repairs.py --brief
python3 -B benchmarks/repairs.py --brief --run codex
python3 -B benchmarks/repairs.py --brief --run claude
```

## Paired CLI repairs

On December 28, 2026, Codex CLI 0.169.0 (`gpt-6-luna`) and Claude Code 2.1.341
(`sonnet`) each ran three tasks with native tools and again with a temporary
read-only TokenSaver 0.10.0 development build. Both used low effort. Each
cell below is one fresh CLI session. The change compares total input including
cache plus output against that client's native session. Positive means more
tokens. [Session data](repairs.csv) includes the unsuccessful repairs.

| Client | Task | Native | Batch first | Change | Native / batch correct |
| --- | --- | ---: | ---: | ---: | --- |
| Codex | Go test failure | 71,876 | 113,883 | +58.4% | No / No |
| Codex | UTF-16 boundary | 64,599 | 65,127 | +0.8% | Yes / Yes |
| Codex | Five JSON files | 101,594 | 63,965 | −37.0% | Yes / Yes |
| **Codex total** | | **238,069** | **242,975** | **+2.1%** | **2/3 each** |
| Claude Code | Go test failure | 25,879 | 15,404 | −40.5% | Yes / Yes |
| Claude Code | UTF-16 boundary | 14,098 | 14,926 | +5.9% | Yes / Yes |
| Claude Code | Five JSON files | 11,927 | 13,491 | +13.1% | Yes / Yes |
| **Claude Code total** | | **51,904** | **43,821** | **−15.6%** | **3/3 each** |

Two of six pairs saved tokens with correct answers. The twelve native tool
calls became eight successful MCP calls. No identical tool arguments repeated
within a final session, though Codex inspected overlapping evidence. Its Go
diagnosis took three batches and replayed 108,572 cached input tokens. Claude
needed one batch there. On the JSON task, Claude's native Grep already found
all five values in one call. The batch returned only 485 bytes from 54,872
bytes of files and still used more session tokens than Grep.

| Client and workflow | Input | Cache reads within input | Output | Wall time | Reported USD |
| --- | ---: | ---: | ---: | ---: | ---: |
| Codex native | 237,484 | 193,872 | 585 | 31.55 s | unavailable |
| Codex batch first | 242,378 | 212,905 | 597 | 32.00 s | unavailable |
| Claude native | 51,171 | 27,003 | 733 | 14.44 s | 0.106678 |
| Claude batch first | 43,036 | 26,235 | 785 | 13.80 s | 0.077654 |

Claude's input includes cache creation and reads. Its USD figures are CLI
estimates and do not establish subscription charges. Codex includes cached
tokens in input and reported zero reasoning tokens in these final sessions.
Claude did not break out reasoning. Timings include CLI startup and exclude
fixture setup and independent verification. Cache warmth and model variability
can move these numbers substantially. One observation per condition cannot
establish a typical effect, accuracy parity or broad workflow coverage.

### What ran

* The first task uses copies of TokenSaver's Go matcher and tests with a
  one-line regression in trailing context. An extra 240 passing subtests
  add noise to a real verbose test log. Both Codex proposals changed ring
  indexing. Applying each separately still failed `TestExactMatchContext`
  and `TestMatchContextWindows`. Claude found the correct boundary twice.
* The second uses the installed Go 1.27.5 standard library's UTF-16 source,
  a seeded boundary regression and a new test. The third checks five ordered
  queue names in generated JSON files with unrelated nested settings.
* The harness verifies each clean Go package and its failing mutation. The
  CLI proposes a replacement line in a read-only session. The harness accepts
  the reference repair with or without the old line and Markdown delimiters,
  applies it to a disposable copy and runs Go tests independently. Other
  proposals fail the automated check even if an alternative could work.
  The CSV separates exact formatting from passing the check. This measures
  diagnosis and patch proposals, excluding autonomous editing and retries.
* Each pair shares the same files and test log, identified by the fixture
  digest. Timings in the logs can vary between pairs. The first condition
  alternates across tasks and clients. Both prompts request inspection.
  The enabled prompt asks for a batch first and permits native follow-ups.
  The server runs over stdio with `--batch-only --no-cache`. Local counters
  verify the calls. No persistent registration is needed.

### Earlier attempts and limits

The [pilot records](repairs-pilot.csv) keep setup and diagnosis separate
from the final pairs. The initial Codex model was unavailable. With optional
guidance Codex made zero MCP calls and Claude made one failed call. The first
batch trials recorded six Codex MCP errors and one Claude MCP error. A
separate Claude repeat reproduced a whole log exhausting the batch budget.
Codex also supplied context without a literal. The server now explains the
required fields and replaces a refused file's partial prefix with retry
instructions, preserving complete siblings when they fit. The final runs
had no MCP errors. Tool choices varied between runs, so these observations
cannot isolate the effect of the server change. Grading was refined during
the pilots to accept Markdown and a standalone correct replacement. Pilot
rows report usage only.

OpenCode 2.4.6 listed [DeepSeek V4.1 Flash Free](https://opencode.ai/docs/console/models/)
but returned `provider.free-limit` on the first native task. The runner stopped
without a paid fallback. No OpenCode pair is included.

### Reproduce the CLI comparison

Run from the project root. The first two commands are local. Each `--run`
command sends selected source files, test output and generated settings to
the named provider as requested by the model. Live sessions consume quota.
Review the fixtures and use a trusted binary. Codex and Claude use existing
logins. OpenCode uses an isolated profile with the explicit free model ID.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 -B benchmarks/repairs.py
python3 -B benchmarks/repairs.py --run codex --guided
python3 -B benchmarks/repairs.py --run claude --guided
python3 -B benchmarks/repairs.py --run opencode --guided
```

Use `--task context`, `--task utf16` or `--task settings` for one pair.
Omit `--guided` to test optional use with the broader inspection tools.
The default JSON lines omit answers, tool arguments and session IDs.
`--diagnose` prints selected arguments, errors and unmatched answers locally
to stderr. Keep those diagnostics private.

## Local agent setup checks

In isolated temporary profiles on Linux, the installed Codex, Claude Code,
OpenCode and Gemini CLIs saved the README registrations. A separate stdio
client ran each saved command and each of the five generated stdio profiles.
All nine initialized, listed `condense` and read the expected first line
from a test README. This checks the launch settings and server. It does
not verify the desktop interfaces, app permissions or a live model call.
The additional client recipes follow their linked documentation.

## Focused source reads

These local comparisons used two builds of the same development tree,
immediately before and after the exact-read changes. Counts include CLI
stdout using `o200k_base`. No model requests or tool schemas are included.

| Synthetic case | Before | After |
| --- | ---: | ---: |
| Initial JSX snapshot | 2,808 | 1,488 |
| Edit at each end of the JSX file | 2,804 | 106 |
| Fifty references inside one Go function | 1,000 | 510 |

The JSX fixture contains `previous heading`, 120 rows of
`  <Item value={x && y} />` and `return old`, all LF-terminated. The edit
replaces the first and last lines with `heading` and `return new`. Both
versions reconstructed the edited file byte for byte. The [regression
test](../internal/inspect/inspect_test.go) also checks a two-line edit budget.

The reference query searched `order_handlers.go` for `recordFee` in
`checkout`, which calls it with integers 0 through 49. All 50 lines and
original line numbers survived. Repeated location labels accounted for
the difference. Files with a single match per scope get no such benefit.

## Focused MCP sessions

The [focus profile](../docs/reference.md#focused-mcp-sessions) keeps four
read-only operations available. We measured two different things below.
The installed clients report whole-session usage. The OpenCode replay
measures request sizes with scripted tool selection.

### Live Claude Code and Codex CLI

We compared an INI lookup and a four-file shipping diagnosis. The second
task needs the failed case in a 1,200-line log, a comparison operator and
three boundary fees derived from code, configuration and requirements.
The grader checks the entire answer after trimming outer whitespace and
verifies that the project is unchanged.

| Client and task | Native | Guided focus | Reduction | Exact answers |
| --- | ---: | ---: | ---: | --- |
| Sonnet, setting | 10,662 | 3,121 | 70.73% | Both |
| Sonnet, diagnosis | 29,824 | 3,941 | 86.79% | Both |
| Luna, setting | 12,281 | 17,001 | −38.43% | Both |
| Luna, diagnosis | 31,084 | 17,593 | 43.40% | Both |
| Total | 83,851 | 41,656 | **50.32%** | 4/4 each |

Each guided run made one successful MCP call. Three saved tokens and
**none saved 90%**. Counts include input, cache reads and output. Removing
cache reads gives 34,835 → 11,302. Do not infer price from those totals.
One run per task and client is too small to predict general savings.

Both arms used short system instructions and low effort. Native Claude
could search and read, and native Codex had a read-only shell. We restricted
the focus arm to MCP for project access and added the documented hint
to use `read` for a small file and `brief` otherwise. Installing the server
alone does not make this change. The comparison includes those tool and
prompt changes. The four native trials were reused across iterations.

The [recorded runs](focus-sessions.json) include the failures as well.
Initially we recommended `brief` for both tasks. All four passed but both
Claude trials needed a retry. An isolated diagnostic call reproduced a
redundant path on the setting lookup. After rewording the hint, three
passed and Claude missed the diagnosis. We then accepted a repeated
filename only when it matched the sole selected file. With no hint,
Codex returned `UNRESOLVED` on the setting without reaching TokenSaver,
and Claude made 11 calls including six errors for the diagnosis. The
unguided total was 80,485 with 3/4 correct. The final guided profile also
clarifies literal searches in its tool description. These are development
trials on the same fixtures. Keep native tools available for general work.

### Codex Luna repeat

After the error messages were made clearer, the two tasks ran again on
`gpt-6-luna` through Codex CLI, native and guided focus, three times each.
All 12 answers were correct.

| Task | Native | Focus MCP | Focus tokens | Correct |
| --- | ---: | ---: | ---: | --- |
| Small setting lookup | 36,847 | 51,063 | 38.6% more | 3/3 and 3/3 |
| Boundary diagnosis | 87,633 | 59,017 | 32.7% fewer | 3/3 and 3/3 |
| Both | 124,480 | 110,080 | 11.6% fewer | 6/6 and 6/6 |

Excluding cached input the totals are 48,959 and 33,710, 31.1% fewer with focus.
The small lookup still costs more with TokenSaver, as before. The clearer
messages did not change that: it makes one successful call, so the cost is
the added tool and instructions. These are Codex only, on two tasks. The rows
are in [focus-sessions-luna.json](focus-sessions-luna.json).

The reader question that Luna had failed, on seek and partial read, was also
rerun three times from the same evidence. It failed all three, answering `EOF`
where the question asks for the Go identifier `io.EOF`. The other four fields
were right and the trace it was given shows `err==io.EOF:true`. The grader was
not changed. The rows are in
[evidence-luna-reader.json](evidence-luna-reader.json).

### OpenCode request sizes

OpenCode 2.4.6 ran each of 24 synthetic questions across ten workflow
families in three profiles. A local responder requested one `brief` and
then acknowledged the result. Each exchange required one successful
MCP call. The evidence matched byte for byte across profiles in all 24.

| Profile | Estimated tokens across both requests | Reduction with focus | At least 90% smaller |
| --- | ---: | ---: | ---: |
| Default OpenCode with standard TokenSaver MCP | 225,485 | 89.39% | 3/24 |
| Same restricted agent, full inspection schema | 33,377 | 28.35% | 0/24 |
| Restricted agent with focus schema | 23,915 | — | — |

The focus requests were smaller for every task. Most of the reduction
came from changing the agent instructions and limiting tool availability.
The default agent used `execute`. Both restricted profiles exposed only
the direct MCP function. Median reductions were 89.17% and 28.11%.
The [recording](opencode-focus.json) counts compact request JSON with
`o200k_base`, including the tool response in the next request. It excludes
generated output and reasoning. No model chose a tool or produced an
answer in this replay. The free provider had returned `provider.free-limit`.
These estimates cannot establish answer quality or overall token savings.

Run from the repository root with the built binary, the benchmark Python
dependencies and the installed clients. OpenCode may refresh its catalog.
The last command uses the logged-in subscriptions and sends synthetic tasks.

```sh
python3 -B benchmarks/opencode_focus.py ./build/tokensaver
python3 -B benchmarks/focus_sessions.py ./build/tokensaver
python3 -B benchmarks/focus_sessions.py ./build/tokensaver --run
```

Add `--unguided` to omit the routing hint. The live runner prints a
JSON record per trial. Results vary with versions, model responses
and prompt caching.

### OpenCode with a preloaded draft

A fourth profile sends a reviewed `brief --auto --agent opencode` draft as
the first message to the focus agent. The local responder then asks for a
separate `verification.txt` through MCP, which proves that the agent can
still read past the draft. That file is absent from the draft. The evidence
before the `Task` section matched the earlier focus recording byte for byte
in all 24 tasks. The same OpenCode 2.4.6 and `o200k_base` serialization
apply. Since the recording above, the focus agent's system prompt grew by
16 tokens, and it is sent in both requests. First requests grew by 10 to 22
tokens and whole exchanges by 20 to 44: focus from 23,915 to 24,725 and
direct from 33,377 to 34,079. The prompt change does not account for all of
that. Standard
requests varied by −12 to +18 tokens. That is why the focus reduction here
is 89.03% with no task at 90%, not 89.39% with three. Repeating the
replay moved each total by less than 100 tokens.

| Profile | Estimated tokens | vs standard | vs focus | At least 90% smaller than standard |
| --- | ---: | ---: | ---: | ---: |
| Default OpenCode with standard TokenSaver MCP | 225,461 | — | — | — |
| Restricted agent with focus schema, two requests | 24,725 | 89.03% | — | 0/24 |
| Preloaded draft, first request only | 12,822 | 94.31% | 48.14% | 24/24 |
| Preloaded draft plus one extra read | 27,276 | 87.90% | −10.32% | 0/24 |

The first-request figure assumes the model answers completely from the
draft. When it needs one more read, the session costs more than a focus
session that calls `brief` once, because the second request repeats the
whole draft. The read itself added 68 tokens per task here. No model produced an
answer in this replay, so these numbers cannot show answer quality. The
[recording](opencode-preload.json) holds all 24 rows.

```sh
python3 -B benchmarks/opencode_focus.py ./build/tokensaver > preload.json
```

The [eight-job diagnostic](opencode_focus_pilot.py) runs native, optional
MCP, preloaded and focus profiles on two tasks with the free models. Two
attempts stopped at the first preloaded job with `provider.free-limit`.
In a manual check that was not recorded, OpenCode reported it as HTTP 429,
and a one-word request to the same model succeeded minutes later. Why the
larger request was refused is unknown. Both attempts are kept in
[the first](opencode-focus-pilot.json) and [second](opencode-focus-pilot-2.json)
recordings. In the second attempt:

| Model | Task | Profile | Total tokens | Steps | MCP calls | Correct | Exact format |
| --- | --- | --- | ---: | ---: | ---: | --- | --- |
| DeepSeek | build (6) | optional MCP | 29,288 | 3 | 0 | yes | no |
| DeepSeek | build (6) | native | 17,275 | 2 | 0 | yes | no |
| MiMo | test fix (1) | native | 24,624 | 3 | 0 | yes | yes |
| MiMo | test fix (1) | optional MCP | 19,561 | 2 | 0 | no | no |

A third attempt ran only the four remaining jobs from an unsaved script and
stopped at the same first preloaded job with `provider.free-limit`. No
recording of it was kept.

Neither optional-MCP run called TokenSaver, so neither result reflects it.
In the first attempt, MiMo's optional run made six MCP calls with three
errors and passed, while native failed, and DeepSeek's native run took
36,975 tokens. One repeat per arm is not enough to separate TokenSaver from
model variance. The preloaded and focus arms have no live result yet.
Recorded runs now include `mcp_failures` (counts per category) and
`mcp_repeats` (calls repeated with identical arguments), so a retry loop
can be diagnosed without guessing.

### OpenCode with a paid model

With the free models exhausted, the same diagnostic ran on the paid
`subq/subq-savant-1.5` through OpenCode 2.4.6. Each run covers both tasks,
four profiles and three repeats, 24 sessions, interleaved so that profiles
share conditions. Totals count input including cache reads and writes,
output and reasoning for every step, including failed tool calls. Every run
below finished with no failed session. Three runs cost $0.086 together, as
reported by OpenCode.

The first run showed that the focus agent spent most of its tokens on
failed calls. Its logs, rerun with tool inputs printed, showed why: the
errors did not say how to recover. A range past the end of a file did not
give the file's length, so the model probed for it about a dozen times.
`locate` rejected absolute paths and log files without naming the call to
use instead. Each later run used a binary with clearer messages: run 2 gave
the line count, accepted absolute paths and pointed from `locate` to
`read`; run 3 spelled out the corrected call and said to drop a stray
`task` field. The server still refuses the same inputs, and the evidence it
returns is unchanged. After run 3, the over-budget message was reordered to keep its
original opening words, which other tools match. That wording change has
not been measured.

| Run | Profile | Tokens | vs native | Pairs ≥90% smaller | Pairs larger | Correct | Exact format | MCP calls / errors |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | Native | 160,233 | — | — | — | 6/6 | 4/6 | — |
| 1 | Optional MCP | 159,226 | 0.6% | 0 | 2 | 5/6 | 4/6 | 0 / 0 |
| 1 | Preloaded draft | 24,250 | 84.9% | 4 | 0 | 6/6 | 4/6 | 10 / 6 |
| 1 | Focus agent | 171,365 | −6.9% | 1 | 2 | 6/6 | 4/6 | 83 / 34 |
| 2 | Native | 198,268 | — | — | — | 6/6 | 4/6 | — |
| 2 | Optional MCP | 182,418 | 8.0% | 0 | 4 | 6/6 | 3/6 | 8 / 0 |
| 2 | Preloaded draft | 36,171 | 81.8% | 3 | 0 | 6/6 | 4/6 | 12 / 6 |
| 2 | Focus agent | 51,054 | 74.3% | 0 | 0 | 6/6 | 3/6 | 38 / 14 |
| 3 | Native | 149,487 | — | — | — | 6/6 | 6/6 | — |
| 3 | Optional MCP | 199,837 | −33.7% | 0 | 3 | 6/6 | 4/6 | 0 / 0 |
| 3 | Preloaded draft | 14,223 | 90.5% | 4 | 0 | 6/6 | 3/6 | 6 / 3 |
| 3 | Focus agent | 28,933 | 80.6% | 2 | 0 | 6/6 | 3/6 | 22 / 11 |

- The focus agent went from 6.9% more than native to 80.6% less, and its
  failed calls fell from 34 to 11. Correctness stayed at 6/6.
- The preloaded draft was the cheapest profile in every run. On the test-fix
  task it answered from the draft with no tool call in all nine sessions. On
  the build task it made 0 to 7 calls.
- Exact format is weaker with TokenSaver than native in run 3 (3/6 against
  6/6), and equal or close in runs 1 and 2. The recordings keep no answers,
  so the cause of each miss is unknown. In a separate diagnostic session a
  miss added `: invalid reference` after the code. Those answers were still
  correct, but a caller that parses the reply would reject them.
- The optional MCP profile rarely called TokenSaver, so its numbers mostly
  measure native tools with a larger tool list. It used MCP in one session.
- Native totals varied from 149,487 to 198,268 between runs on identical
  jobs. These are two tasks with one model and three repeats each. They are
  not a coverage estimate and do not replace the 288-session study.

An earlier attempt stopped when a preloaded session timed out after 150
seconds and reported no usage. It is kept in
[opencode-subq-pilot-0.json](opencode-subq-pilot-0.json). The runs are in
[run 1](opencode-subq-pilot-1.json), [run 2](opencode-subq-pilot-2.json) and
[run 3](opencode-subq-pilot-3.json).

```sh
python3 -B benchmarks/opencode_focus_pilot.py ./build/tokensaver --run --paid subq/subq-savant-1.5 --repeats 3 --budget 0.5
```

A fourth run followed the review fixes and was the first to record answers.
It cost $0.026.

| Run | Profile | Tokens | vs native | Correct | Exact format |
| --- | --- | ---: | ---: | ---: | ---: |
| 4 | Native | 159,242 | — | 6/6 | 5/6 |
| 4 | Optional MCP | 232,861 | −46.2% | 6/6 | 4/6 |
| 4 | Preloaded draft | 15,020 | 90.6% | 6/6 | 3/6 |
| 4 | Focus agent | 43,699 | 72.6% | 5/6 | 3/6 |

The failed focus answer held the right statement inside two sentences of
narration, which the grader rejects. The native miss wrapped its answer in
backticks. In the TokenSaver format misses the model copied
`: invalid reference` from the compiler line into its reply. The recording is
[run 4](opencode-subq-pilot-4.json).

The runs above copied the user's whole OpenCode database, session history
included, into the temporary profile. `--paid` now creates a new database
holding only the credential and migration rows, and reads the user's file
read-only. The run stops before a job could exceed `--budget` (at most $1).
It also stops at the free-model limit, or once timeouts or other failed
sessions reach two, or one in 48 jobs for longer runs. They need not be
consecutive. A timed-out job is charged at the
highest cost seen so far. The budget check is client-side: it cannot stop a
session that is already running, so only a provider-side key limit is a hard
cap. Longer runs tolerate proportionally more stray failures.

### All 24 tasks with a paid model

The same four profiles then ran all 24 synthetic tasks in ten families,
three repeats each, 288 sessions, on `subq/subq-savant-1.5` for $0.217. No
session failed to run. This is one model, so it is **not** the release study
in [METHOD.md](METHOD.md), which needs two free models. The tasks are the
ones used during development, so they are not a holdout.

| Profile | Tokens | vs native | Median pair | Pairs ≥90% smaller | Pairs cheaper | Correct | Exact format |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Native | 1,405,637 | — | — | — | — | 69/72 | 65/72 |
| Optional MCP | 1,546,347 | −10.0% | −1.6% | 0/72 | 25/72 | 70/72 | 64/72 |
| Preloaded draft | 145,494 | 89.6% | 94.6% | 50/72 | 72/72 | 68/72 | 63/72 |
| Focus agent | 418,320 | 70.2% | 74.8% | 8/72 | 70/72 | 70/72 | 68/72 |

Excluding cached input, the preloaded draft saved 86.8%, the focus agent
73.7% and optional MCP 5.3%.

The release gate in [METHOD.md](METHOD.md) allows no paired loss. Each
TokenSaver profile had some against native on the same job:

| Profile | Correct answers lost | Exact-format matches lost | First request, median |
| --- | ---: | ---: | ---: |
| Native | — | — | 4,962 |
| Optional MCP | 1 | 6 | 5,016 |
| Preloaded draft | 2 | 5 | 792 |
| Focus agent | 2 | 3 | 664 |

Read the savings with these limits:

- 47 of the preloaded draft's 50 pairs at least 90% smaller made no tool
  call at all. The draft answered them.
- None of optional MCP's 24 cheaper correct pairs used TokenSaver
  successfully.
- The focus agent starts from a much shorter system prompt and one tool.
  That setup, not TokenSaver's output, explains much of its gap. A later run
  compared it with a [native agent restricted to a short
  setup](#focus-agent-against-a-restricted-native-agent).

Cheaper correct pairs, median saving per pair and pairs at least 90% smaller:

| Family | Optional MCP | Preloaded draft | Focus agent |
| --- | --- | --- | --- |
| build | 4/12, −17.8%, 0 | 12/12, 89.3%, 6 | 12/12, 64.7%, 1 |
| configuration | 1/6, −1.7%, 0 | 6/6, 94.6%, 4 | 5/6, 48.8%, 0 |
| diff | 4/6, 0.4%, 0 | 5/6, 91.2%, 3 | 4/6, 79.6%, 0 |
| docs | 4/6, 20.5%, 0 | 6/6, 94.8%, 4 | 6/6, 77.6%, 1 |
| implementation | 1/6, −4.6%, 0 | 6/6, 93.3%, 5 | 6/6, 79.2%, 0 |
| logs | 0/6, −17.6%, 0 | 6/6, 89.7%, 3 | 6/6, 79.4%, 1 |
| navigation | 1/6, −8.0%, 0 | 3/6, 95.9%, 5 | 6/6, 81.1%, 1 |
| refactor | 3/6, −22.5%, 0 | 6/6, 93.3%, 6 | 6/6, 70.7%, 0 |
| small file | 1/6, −1.1%, 0 | 6/6, 89.9%, 2 | 6/6, 80.1%, 1 |
| test fix | 5/12, −0.3%, 0 | 12/12, 96.2%, 12 | 11/12, 70.8%, 3 |

Total savings against native and correct answers:

| Family | Optional MCP | Preloaded draft | Focus agent | Native correct |
| --- | --- | --- | --- | --- |
| build | −17.4%, 12/12 | 83.9%, 12/12 | 70.4%, 12/12 | 11/12 |
| configuration | −14.7%, 6/6 | 83.2%, 6/6 | 41.9%, 6/6 | 6/6 |
| diff | 3.0%, 6/6 | 88.1%, 5/6 | 78.6%, 4/6 | 6/6 |
| docs | 14.6%, 6/6 | 91.2%, 6/6 | 78.3%, 6/6 | 6/6 |
| implementation | −10.5%, 6/6 | 86.3%, 6/6 | 75.0%, 6/6 | 6/6 |
| logs | −24.7%, 6/6 | 88.1%, 6/6 | 78.3%, 6/6 | 6/6 |
| navigation | −3.9%, 4/6 | 95.0%, 3/6 | 82.1%, 6/6 | 4/6 |
| refactor | −17.3%, 6/6 | 93.3%, 6/6 | 65.3%, 6/6 | 6/6 |
| small file | −1.6%, 6/6 | 89.6%, 6/6 | 80.3%, 6/6 | 6/6 |
| test fix | −14.0%, 12/12 | 96.2%, 12/12 | 59.9%, 12/12 | 12/12 |

Each cell is savings against native and correct answers.

- **No profile reaches 90% overall.** The preloaded draft is closest.
- **Optional MCP costs more than native with this model.** TokenSaver was
  used successfully in 7 of 72 sessions; the rest paid for the extra tool
  and instructions without using them.
- **The focus agent still makes many failed calls:** 134 of 319, mostly
  refused arguments (66) and over-budget reads (41).
- **Wrong answers.** One navigation question is ambiguous: it asks for the
  "fallback string" of a function whose special case and default could both
  be read that way. It accounts for six failures, in native, optional and
  preloaded profiles. Of the other five, four had the right values in the
  wrong format (`limit=42` for `limit 42`, narration before the answer) and
  one repeated the same ambiguity on a sibling question. The grader was not
  changed.
- The preloaded draft still needs a person to run `brief`, review it and
  send it. Every draft matched its reviewed evidence digest.

The rows are in [opencode-subq-study.json](opencode-subq-study.json).

```sh
python3 -B benchmarks/opencode_focus_pilot.py ./build/tokensaver --run --paid subq/subq-savant-1.5 --all-tasks --budget 0.6
```

### Focus agent against a restricted native agent

How much of the focus agent's saving comes from its short setup? The same 24
tasks ran three times with a native agent limited to `read` and `grep`, given
a short system prompt, interleaved with the focus agent
([opencode_restricted_native.py](opencode_restricted_native.py)). 144
sessions on `subq/subq-savant-1.5` cost $0.080.

| Profile | Tokens | First request, median | Correct | Exact format |
| --- | ---: | ---: | ---: | ---: |
| Restricted native | 634,257 | 942 | 67/72 | 61/72 |
| Focus agent | 342,263 | 664 | 69/72 | 62/72 |

The focus agent used **46.0% fewer tokens**, median pair 39.8%. It was cheaper
in 47 pairs and more expensive in 25, answered correctly where restricted
native failed in four and failed where it passed in two. The 70.2% against the
full native agent is from a separate run, in which the focus arm itself used
418,320 tokens against 342,263 here, so the two figures are not an exact
comparison. Much of that gap still comes from the setup. 109 of the focus
agent's 265 calls failed in this run.

| Family | Focus vs restricted native |
| --- | ---: |
| test fix | 76.6% fewer |
| diff | 73.8% fewer |
| build | 53.0% fewer |
| logs | 52.4% fewer |
| docs | 44.6% fewer |
| configuration | 1.2% more |
| small file | 4.2% more |
| implementation | 21.2% more |
| navigation | 23.6% more |
| refactor | 156.5% more |

TokenSaver pays off on large logs, builds and diffs. On source files that
native `read` and `grep` already handle, it costs more. The rows are in
[opencode-subq-restricted.json](opencode-subq-restricted.json).

### Harder tasks

Eight new synthetic tasks check accuracy where trimmed context is riskiest:
two that trace state, two on conditions and exceptions, two that need every
match, two small lookups ([opencode_quality.py](opencode_quality.py)). The
expected values come from running the fixture code. Three repeats on
`subq/subq-savant-1.5` cost $0.039.

| Profile | Tokens | vs full native | Correct by the grader | State | Conditions | Exhaustive | Small |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Native | 404,616 | — | 23/24 | 5/6 | 6/6 | 6/6 | 6/6 |
| Preloaded draft | 25,729 | 93.6% | 19/24 | 4/6 | 6/6 | 3/6 | 6/6 |
| Focus agent | 85,881 | 78.8% | 21/24 | 6/6 | 5/6 | 4/6 | 6/6 |

Reading the failed answers: all five exhaustive failures named exactly the
right seven files with a `src/` prefix, which the question did not forbid
clearly enough. Two preloaded or focus failures gave the right value followed
by an explanation, against the requested format. One preloaded answer on state
tracing gave the right value in bold after its working, which the grader also
rejects. The one wrong value came from native. The grader was not changed.
These are compared with the full native agent, so the savings include the
setup difference described above. The rows are in
[opencode-subq-quality.json](opencode-subq-quality.json).

The same tasks ran once each on `gpt-6-luna` through Codex CLI, native and
guided focus ([codex_quality.py](codex_quality.py)). Focus answered 6 of 8
correctly and native 5 of 8. Both failed the two state traces. Counting all
input, focus used 167,208 tokens against 111,883, **49% more**: these files
are small, so there is nothing for TokenSaver to remove. Without cached input
it is 36,145 against 52,036, 31% fewer. The rows are in
[codex-quality-luna.json](codex-quality-luna.json).

### Failed calls after clearer messages

Traces of the focus agent's worst study tasks showed refusals about character
excerpts that named a rule without a usable call. Those refusals now carry a
complete `select` call. The traces were not recorded, and every recording
above was made with a binary from before this change, so **its effect on
failed calls and tokens is unmeasured**.

A reminder to copy no extra words, added after the task in a preloaded draft,
made exact format worse, 2 of 10 against 4 of 10, and cost 43% more tokens, so
it was not adopted ([recording](opencode-subq-format-ab.json)).

Optional MCP's extra cost is mostly extra steps. Its first request was a
median 54 tokens larger than native's, under 1% of a session, while it took
21 more steps across 72 sessions. A shorter tool description cannot close a
10% gap, so none was tried.

### Draft header wording

On the build task the preloaded draft often read the log again although the
draft already held the error line. Replacing "Read more if incomplete" was
tested on the paid model with ten sessions per arm, alternating arms:

| Test | Arm | No tool call | Tokens | Correct | Exact format |
| --- | --- | ---: | ---: | ---: | ---: |
| [A](opencode-subq-header-ab.json) | current | 2/10 | 80,684 | 10/10 | 4/10 |
| [A](opencode-subq-header-ab.json) | "reply without tools" | 10/10 | 13,185 | 10/10 | 0/10 |
| [B](opencode-subq-header-ab2.json) | current | 4/10 | 49,359 | 10/10 | 2/10 |
| [B](opencode-subq-header-ab2.json) | plus a format sentence | 8/10 | 20,490 | 10/10 | 2/10 |
| [Gap](opencode-subq-header-gap.json) | current | 0/10 | 69,627 | 10/10 | 10/10 |
| [Gap](opencode-subq-header-gap.json) | plus a format sentence | 0/10 | 76,454 | 10/10 | 10/10 |

These three recordings came from an unsaved script and name no model or
binary. All used `subq/subq-savant-1.5` on build task 6.
[opencode_header_ab.py](opencode_header_ab.py) repeats the test and records
both.

The gap test needs a fact the draft does not hold; both wordings still read
it. The wording was **not** changed: the shorter version lost exact format,
and one task with one obvious gap cannot show that a model will never trust
an incomplete draft.

## Fresh holdouts for command condensation

These holdout checks are sampled: they look only for hand-picked facts. For
complete checks, see [release targets](RELEASE_TARGETS.md).

The 48 [verbose captures](METHOD.md) were tuned on. [holdout.py](holdout.py)
generates 21 new captures with the facts each must keep, checked beside
their own record. Run it from the repository root.

| Measure | o200k_base |
| --- | ---: |
| Aggregate reduction | **22.9%** (195,080 → 150,358) |
| Captures at least 90% smaller | 8/21 |
| Captures that lost a required fact | 0/21 |

A later change to the `cargo test` and npm test reducers raised this to
26.7% with 9 of 21 at least 90% smaller and no lost fact
([rows](holdout-after-b6.json)). Both reducers were changed because of these
captures, so that figure is no longer a measure of unseen output.

Why the rest passes through: service logs, `tsc`, `mypy` and `grep` output
hold lines that are all distinct, and dropping one would lose a fact. There is
no filter for database migrations or a shell script. The Maven view is
rejected by the safety check because it rewrites the compiler's lines.

Compiler output from `gcc`, `cargo` and `make`, verbose Go and pytest runs
and all three diffs shrank by 70% to 99%. Service logs, `tsc`,
`go build`, database migrations, `grep` output, and in this run an npm test
and a failing `cargo test`, passed through almost or entirely unchanged. The 97.94% figure
for the tuned suite does not describe unseen output.

The [first run](holdout-first.json) lost one fact: `cargo build` dropped the
line saying where an immutable borrow happened. The reducer now keeps
secondary labels, notes and suggestions, and the holdout was run again. That
one capture is no longer unseen.

The checker was also tightened after the first run, so its 22.96% came from
a looser check: facts were not all tied to their own record, and the fact
counts of six cases changed. [holdout.json](holdout.json) now pins each
case's facts by digest.

### Ten further captures

[holdout_fresh.py](holdout_fresh.py) was written after the fixes above and
run once. No reducer was changed for it.

| Measure | o200k_base |
| --- | ---: |
| Aggregate reduction | **14.8%** (68,653 → 58,471) |
| Captures at least 90% smaller | 3/10 |
| Captures that lost a required fact | 0/10 |

`npm install`, `git diff` and `eslint` shrank by 90% to 98%. `mypy`,
collection errors from `pytest`, an access log, `find`, a shell script and a
Maven build passed through; the safety check rejected the Maven view. The
`terraform plan` view dropped 31 bytes and grew by 16 tokens. The author
knows the reducers, so these are unseen captures, not independent ones. The
rows are in [holdout-fresh.json](holdout-fresh.json).

## OpenCode reader requests

How much does the initial request shrink when we already have everything
needed for a question? We ran OpenCode 2.4.6 on the 24 synthetic tasks
from the [workflow study](METHOD.md#paired-opencode-study), once per
profile. All three profiles received the same TokenSaver preview for each
task. This holds the evidence constant and isolates the effect of changing
the OpenCode agent. The original questions span ten workflow families.

| First request | Tool definitions | Total estimated tokens | Range per task |
| --- | ---: | ---: | ---: |
| OpenCode default agent | 12 | 112,611 | 4,605–4,747 |
| Default with all tools denied | 0 | 13,209 | 466–611 |
| TokenSaver reader | 0 | 9,186 | 299–441 |

The reader reduced the first request by 91.84% against the default
(median 91.35%, 24/24 at least 90%). Compared with denying tools alone
it saved 30.46% (median 29.41%, 0/24 at least 90%). Most of the reduction
came from disabling tools. That also removes the ability to look up a
missing fact. For tasks needing further research or execution, keep your
regular tools.

The [local comparison](opencode_requests.py) runs the installed CLI in
a fresh profile for each request. It uses a temporary loopback endpoint
with a fixed reply. It checks the submitted evidence and tool list,
counts compact request JSON with `o200k_base` and saves only [counts and
prompt digests](opencode-requests.json). The custom provider, request
format, working path and OpenCode version can affect those counts. They
exclude responses, reasoning, retries and follow-up turns. OpenCode can
refresh its model catalog during startup.

**Live validation is pending.** The DeepSeek free model returned
`provider.free-limit` on a synthetic probe. No paid fallback ran. The
local responder checks the CLI integration and cannot grade model answers,
measure billable usage or establish whole-session savings or user coverage.

```sh
python3 -B benchmarks/opencode_requests.py ./build/tokensaver
python3 -B benchmarks/opencode_reader_trials.py --binary ./build/tokensaver
```

The second command only previews both free model IDs for every task.
The [paired reader trial](opencode_reader_trials.py) is separate from the
MCP gate. It compares native tools with `ask opencode`, checks preview
digests before sending, grades exact format and correctness separately,
and totals reported input including cache, output and reasoning. Each
family requires two of three cheaper correct pairs for every task and
model. A complete result also reports how many individually passed on
both sides while saving at least 90%. Check regressions even if coverage
and aggregate savings look good.

When free quota is available and you have verified current pricing, adding
`--run` sends up to 288 synthetic sessions. Save stdout to a new JSONL
file and use `--report FILE` for a complete run. A provider error, invalid
response or unexpected cost stops the trial. Partial results stay unscored.

## OpenCode free models

On December 28, 2026, OpenCode 2.4.6 ran 22 fresh sessions against generated
files using two [free OpenCode models](https://opencode.ai/docs/console/models/).
Each session used a direct model ID, a temporary project and an isolated profile.
The measurements used the local 0.10.0 development build with analytics off.
No routing service or agent hooks participated. Only the MCP conditions
registered tokensaver. Its shell and file result cache were disabled.

Each cell below sums three separate sessions. The questions asked for a compiler
error buried in progress output, a setting in a long file and a fatal error
surrounded by warnings. The model chose its search terms. Every final answer
included the requested message and source location or the correct setting.
One trial per model, method and question is too small to estimate general coding accuracy.

| Model | Full read | Native grep | Direct MCP read with `match` |
| --- | ---: | ---: | ---: |
| MiMo V2.6 Flash Free | 81,734 | 29,473 | 29,738 |
| DeepSeek V4.1 Flash Free | 86,388 | 30,684 | 30,745 |
| **Input tokens** | **168,122** | **60,157** | **60,483** |
| Correct lookups | 6/6 | 6/6 | 6/6 |

Direct MCP used **64.0% less input than forced reads** and **0.54% more
than native grep**. The comparison includes all model steps and all provider
cache reads and writes. Output plus reasoning totaled 1,248 for full reads,
873 for grep and 1,078 for direct MCP. OpenCode reported zero cost throughout.
The [per-session data](opencode-free.csv) separates uncached input, output
and reasoning. Cache warmth varies with request order.

Using the new whole-session accounting convention (input including cache
plus separately reported output and reasoning), these same six lookups
totaled **169,370** tokens for full reads, **61,030** for grep and **61,561**
for direct MCP. Direct MCP used 63.65% fewer than full reads and 0.87% more
than grep. This retrospective calculation uses the original CSV. It cannot
establish coverage or overall savings on the expanded task suite.

### Three files in one task

The remaining four sessions asked all three questions at once.

| Model | Requested grep | Requested MCP batch |
| --- | ---: | ---: |
| MiMo | 86,480 (mixed) | 10,036 |
| DeepSeek | 10,491 | 10,459 |

All four responses contained the required facts. MiMo read all three files
before calling grep, so its 86,480-token run is excluded from grep comparisons.
DeepSeek called grep three times in one model step. A single MCP batch
replaced those three calls but reduced input by only 32 tokens. Fewer calls
do not necessarily save a model round trip.

A separate MiMo discovery probe incurred a failed tool search, a glob,
a discovery call and two lookups. It consumed 26,573 input tokens. The
probe used a different prompt and is excluded from both tables. Prefer a
known tool directly. Native grep remains a good default for one literal.

### Reproduce

Check `opencode models --standalone` and the provider's current pricing before
running. The commands below send synthetic data to the selected provider.
Use a clean OpenCode profile without plugins, MCP servers, global rules or
routing overrides to isolate the methods. The original run used temporary HOME
and XDG directories. Each command prints one JSON object per trial.

```sh
go build -o ./build/ ./cmd/tokensaver
export TOKENSAVER_ANALYTICS=off
for model in opencode/mimo-v2.6-flash-free opencode/deepseek-v4.1-flash-free
do
  python3 benchmarks/opencode.py --model "$model" --run \
    --methods grep direct grep-all batch builtin
done
```

Check `route_matches`, tool arguments and the complete answer before comparing
results. A substring check cannot certify reasoning or exclude a contradictory
answer. These are retrieval tasks. They do not measure edit quality or the cost
of a long development session.

## OpenCode and SubQ evaluation

On December 18, 2026, I ran OpenCode v2.4.6 from the terminal with
`--standalone --archived --format json -m subq/subq-savant-1.4`. Each trial started
a new session in a temporary directory. Only generated fixtures went into the
task prompts. No global client configuration changed.

## File lookups

Each cell shows the sum of input tokens over all model steps, including provider
cache reads and writes. A cross marks a wrong or missing answer. All other
answers matched the fixture. One trial per cell, no averaging.

| Question | Built-in read | v0.1, discovery | v0.2, discovery | v0.2, direct with match |
| --- | ---: | ---: | ---: | ---: |
| Compiler error at line 426 | 71,262 | 99,526 | 130,070 | 62,657 |
| Setting at line 434 | 110,714 | 174,545 ✗ | 95,176 | 62,443 |
| Fatal error among 899 warnings | 71,230 | 99,318 ✗ | 95,168 | 62,428 |
| **Total** | **253,206** | **373,389** | **320,414** | **187,528** |
| **Correct** | **3/3** | **1/3** | **3/3** | **3/3** |

The old summary lost the setting and filled its diagnostic sample with warnings.
SubQ answered UNKNOWN twice. Raising per-call limits beyond server limits did
not recover the setting. Both read tools now support case-sensitive literal
filtering before summarization. Fatal diagnostics have a separate budget.
The direct instructions let SubQ choose a search literal and skip discovery.
It retrieved each answer in 35–44 characters. This combination cut total input
by **25.9%** against forced full reads. Discovery with the new version still used
**26.5% more** input than those reads. In the worst run, SubQ searched for the
tool, read the summary and then made a separate literal lookup.

In a separate free-choice settings test, SubQ used built-in grep both times.
Input was 62,223 without MCP and 62,370 with MCP registered. For a known
literal, built-in grep is an excellent choice. Registering the server alone
does not guarantee savings.

## Coding and command checks

A generated Go package charged a fee per item instead of once per order.
I gave the model the source and an 846-line real `go test -v` log and asked
for the failing subtest and corrected return statement. Both answers identified
`TestCharge/cart211` and proposed `return items*cents + fee`. I applied each
answer separately and both passed all 420 subtests.

| Run | Total input | Uncached input | Output + reasoning | OpenCode reported cost |
| --- | ---: | ---: | ---: | ---: |
| Built-in | 105,593 | 43,001 | 762 | 0.005307 |
| Direct MCP | 99,841 | 34,177 | 1,266 | 0.004707 |

Input fell **5.4%**. SubQ made a second MCP call to check the failures and
used more reasoning. The baseline also made a file discovery step. This
comparison measures the whole workflow, including model choices.

A script printed the warning-heavy log to stderr and exited 7. With
`--allow-shell` and `max_lines: 15`, SubQ reported the correct status and fatal
diagnostic. OpenCode denied its own noninteractive shell request. There is no
valid shell savings comparison. Enabling the MCP shell grants separate command
execution authority.

## Source inventories

Use [`locate`](../docs/reference.md#locate-literals-across-source-files) when
you need locations or counts. For decisions that depend on surrounding
logic, read the relevant code. Returning locations omits the matching text.

The [offline replay](locate_replay.py) used the same 48 literal queries and
six installed trees as the numbered searches below. Both tools ran from
each subtree root. The filters here include JavaScript variants such as
`.mjs` and `.cjs`. The npm dependency tree used the explicit dependency
option. Every file, matching line, count and shared path agreed with
ripgrep across 19,109 term-line matches. For single-term excerpts we
also checked 19,808 windows, including byte offsets and overlapping hits.

[Recorded results](locate-replay.json) use `o200k_base` on ripgrep stdout
and MCP arguments plus returned text for every page. They exclude native
command input, MCP envelopes, tool descriptions, reasoning and follow-up
reads. The six batches each combine the eight terms for one tree and
compare with eight separate searches. They reuse the single-query cases.

| Requested evidence | Native baseline | Native tokens | MCP tokens | Reduction | Median | Smaller | ≥90% |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Locations | `rg -nF` | 1,142,633 | 69,069 | 93.96% | 78.42% | 45/48 | 8/48 |
| Locations | `rg -noF` | 242,477 | 69,069 | 71.52% | 57.88% | 42/48 | 0/48 |
| Excerpts ±12 characters | `rg -nF` | 1,142,633 | 318,664 | 72.11% | 16.98% | 32/48 | 4/48 |
| Counts by file | `rg -cF` | 41,857 | 38,310 | 8.47% | −10.77% | 13/48 | 0/48 |
| Totals only | `rg -cF` | 41,857 | 1,770 | 95.77% | 93.04% | 41/48 | 29/48 |
| Batched locations | `rg -nF` | 1,142,633 | 60,906 | 94.67% | 84.31% | 6/6 | 1/6 |
| Batched locations | `rg -noF` | 242,477 | 60,906 | 74.88% | 71.51% | 6/6 | 0/6 |
| Batched counts by file | `rg -cF` | 41,857 | 29,495 | 29.53% | 16.71% | 4/6 | 0/6 |
| Batched totals and shared paths | `rg -cF` | 41,857 | 991 | 97.63% | 96.70% | 6/6 | 4/6 |

Long minified lines dominate the full-line baseline. `rg -noF` prints
each occurrence and can repeat a line number. `locate` reports a line
once per term. `rg -cF` lists each file's count. A local script summing
these counts before the agent sees them can cost less than the MCP
summary. For small per-file counts native search usually won.

### Live migration inventory

The [fixture](locate_sessions.py) asks for two file totals, two line
totals and the exact sorted paths containing both API names across 42
synthetic TypeScript files. Each client ran once per mode. The MCP prompts
included a short argument hint. The standalone reader received the CLI
summary up front with tools disabled. The summary and reader runs followed
the first comparison and reused its native baseline. These sessions preceded
the final directory grouping and catalog wording change.

| Client | Native | MCP counts | MCP summary | Standalone reader |
| --- | ---: | ---: | ---: | ---: |
| Codex Luna | 50,284 pass | 19,863 pass | 19,629 pass | 5,665 **fail** |
| Claude Sonnet | 11,193 pass | 13,227 pass | 9,852 pass | 1,061 pass |

[Session totals](locate-sessions.json) include cached input and output.
Codex's native run used four commands, two of which failed. Each MCP
run took one call. Claude used two native searches, then one additional
search with MCP counts and two with MCP summary. Summary reduced total
tokens by 60.96% on Codex and 11.98% on Claude. Claude's per-file MCP
counts increased them by 18.17%. The cheaper Codex reader failed the
exact answer check. No run changed the project. This one task cannot
establish typical savings, cost, accuracy or overall workload coverage.

Run the offline comparison and preview the live fixtures with the
benchmark Python dependencies, Go, npm and ripgrep installed. Add `--run`
to either session command to use the installed Codex and Claude clients
and spend subscription usage.

```sh
python3 -B benchmarks/locate_replay.py ./build/tokensaver --npm /usr/lib/node_modules/npm
python3 -B benchmarks/locate_sessions.py ./build/tokensaver
python3 -B benchmarks/locate_sessions.py ./build/tokensaver --followup
```

## File discovery

The [listing replay](path_replay.py) ran `git ls-files` on a temporary
index of the Go source under `internal` at `3156439` and six sorted
`rg --files` queries on the same installed Go, Python and npm trees as
the numbered searches below. Each query used the relevant source
extension. A separate parser expanded each grouped row and verified all
2,122 paths in order, including the one MCP continuation. It also checked
every full recall against the command bytes.

| Interface | Direct tokens | Grouped tokens | Reduction | Smaller | Saved ≥90% |
| --- | ---: | ---: | ---: | ---: | ---: |
| CLI with `TOKENSAVER_RUN=paths` | 20,928 | 10,380 | 50.40% | 6/7 | 0/7 |
| MCP shell with `name=paths` and CLI continuation | 20,928 | 10,474 | 49.95% | 6/7 | 0/7 |

The [recording](path-replay.json) counts the command string or MCP arguments
and response text using `o200k_base`. It includes the opt-in setting, a
fixed sample recall ID, and the command and answer for `--paths-after`.
It excludes the additional audit reads, tool schemas and model turns.
The small Python unittest listing cost more in both comparisons.

### Reader accuracy on similar filenames

Both clients received the same synthetic question about five full paths
in 181 entries, with similar filenames in 16 directories. The grader
required the exact paths and order. We supplied the text using
`ask --evidence-stdin` at low effort with tools disabled. Luna saw the
grouped version first and Sonnet saw the ordinary version first.

| Reader | Full listing | Grouped | Matching full paths only |
| --- | ---: | ---: | ---: |
| Codex Luna | 7,729 pass | 6,140 fail | 5,624 pass |
| Claude Sonnet | 4,533 pass | 2,643 pass | 1,045 pass |

These [six requests](path-sessions.json) include input, cached reads and
output. **Luna lost a correct answer on grouped paths.** Grouping for
`rg --files` and `git ls-files` remains opt-in. In a separate follow-up
we filtered the stored listing locally with `recall --grep` for the exact
requested suffixes before sending it. Both readers passed. Combined
usage fell 45.61% from full listings (73.02% excluding cache reads).
The follow-up assumes a known filter and no prior model turn. Native
filename filters can also supply these paths. One question cannot
establish accuracy or savings for everyday work.

```sh
python3 -B benchmarks/path_replay.py --binary ./build/tokensaver
python3 -B benchmarks/path_sessions.py --binary ./build/tokensaver
```

The second command checks local drafts only. Add `--selected` for the
filtered follow-up. Adding `--run codex` or `--run claude` sends requests
and may use quota.

## Numbered searches

We ran 48 literal `rg -nF` searches over installed Go, Python and JavaScript
sources with sorted paths. The [replay](search_replay.py) compares every
unchanged reply directly and independently expands every compact reply.
All 19,042 matches reconstructed in order, including paths, line numbers,
whitespace and diagnostics. The [recorded counts](search-replay.json)
use `o200k_base` and include the complete recall hint with a fixed sample ID.

| Baseline | Before | TokenSaver | Reduction | Smaller | Larger |
| --- | ---: | ---: | ---: | ---: | ---: |
| Plain ripgrep | 1,176,287 | 1,034,221 | 12.08% | 40/48 | 0/48 |
| Previous TokenSaver build | 1,157,874 | 1,034,221 | 10.68% | 41/48 | 0/48 |
| Ripgrep with `--heading` | 1,046,668 | 1,034,221 | 1.19% | 17/48 | 29/48 |

The 24 pilot searches covered Go `net`, Python `asyncio` and npm `lib`
(34.15% less than raw). We repeated the same terms in Go `cmd/go`,
Python `unittest` and npm `node_modules` (8.04% less). The largest matches
came from minified JavaScript. The complete lines remain visible. No case
saved 90%. A native search with headings often costs less. These figures
measure search output only. They cannot establish agent accuracy, whole
session savings or how often a real user will run these queries.

Run with ripgrep, Go, Python and an installed npm source tree. For a
comparison with an earlier build, add `--previous /path/to/older/tokensaver`.
The result hashes identify changes to the local source versions.

```sh
python3 -B benchmarks/search_replay.py --binary ./build/tokensaver --npm /usr/lib/node_modules/npm
```

### Literal excerpts from minified files

When the question only needs nearby text, [column excerpts](../docs/reference.md#find-text-in-long-lines)
can replace long matching lines. We ran the eight JavaScript queries above
against every matching `*.min.js` dependency in npm. All 47 file and term
pairs across 13 files are included, even small bundles. The
[replay](column_replay.py) independently calculates each occurrence,
surrounding 80 Unicode code points on either side, merged intervals, byte
positions and source lengths. It rejects missing, extra or altered excerpts.
Both CLI and MCP preserved all 697 occurrences. The
[recorded counts](column-replay.json) include all 51 MCP replies with
page headers in `o200k_base`.

| Output for the 47 lookups | Tokens | Reduction vs full lines |
| --- | ---: | ---: |
| Full matching lines with path and number | 671,738 | — |
| CLI excerpts with raised limits | 40,515 | 93.97% |
| MCP excerpts with default limits | 40,672 | 93.95% |
| Literal hits and positions only (`rg -nHoF --column`) | 12,785 | 98.10% |

All MCP outputs were smaller than complete lines, 33/47 saved at least
90% and the median reduction was 92.21%. The native location query was
smaller in every case when no surrounding text was needed.

We also reran the full **48 searches**. Only for the eight dependency
queries, we used `rg -l` to discover matching minified files, requested
excerpts for those files, and kept full numbered results for other files.
Every original matching line was accounted for across the two sets.
Including discovery, this explicit workflow used 403,790 vs 1,176,287
output tokens, down **65.67%**. The median reduction was **24.16%**.
40/48 searches were smaller, eight tied and three saved at least 90%.
This workflow needs extra requests and omits distant context in bundles.
Use it only if excerpts are sufficient. These counts exclude request
arguments, model reasoning, setup and follow-up reads.

```sh
python3 -B benchmarks/column_replay.py --binary ./build/tokensaver --npm /usr/lib/node_modules/npm
```

### Kiro CLI on one minified file

Kiro CLI 3.14.0 inspected a synthetic one-line JavaScript file with 280
registrations. The question asked for the four exact `shipment` handler
names and timeouts in order, amid similarly named events. The native
agent had read tools. The MCP agent also had `condense` and a suggested
literal request. The reviewed `ask` reader got a 1,197-byte prompt over
stdin, including the same 755 bytes of excerpts from the 15,852-byte
file. Its temporary agent had no configured tools. Each completed
response was compared with the full expected string.

| Model | Native credits | MCP credits | Reviewed reader credits |
| --- | ---: | ---: | ---: |
| Kimi K3 | 1.28186 pass | two stopped runs | 0.91451 pass |
| Grok 4.7 | 3.54197 fail | 0.73238 pass | 0.47638 pass |

- Kimi's first MCP attempt made at least 18 calls, including at least
  17 errors. We stopped it. After adding guidance to oversized reads,
  we repeated the attempt with a three-error stop. The limit fired.
  Neither run returned final credit accounting. We cannot report total
  spend across attempts or assume that error hints resolve model retries.
  The completed reader used **28.66% fewer credits** than native.
- Grok missed the first field in its native answer. Its single MCP call
  returned all four pairs. MCP saved **79.32%** and the reviewed reader
  saved **86.55%** in credits relative to that failed native run.
- The reader was added after seeing the MCP failures. These are seven
  [attempts](column-sessions.json) on one question, with shared controls
  and two unknown costs. Credit differences cannot establish token
  savings or predict performance on another task.

#### Kiro retry investigation

Four follow-ups used the same question, file, models and exact grader.
A temporary stdio relay recorded tool arguments and errors on the synthetic
fixture in the first three attempts. The fourth ran directly. The
[recording](column-sessions.json) retains all eleven attempts, including
three stopped runs with unknown costs.

| Model and change | MCP calls | MCP errors | Fields correct | Credits |
| --- | ---: | ---: | ---: | ---: |
| Kimi, trace with original description | 3 | 3 | stopped | unknown |
| Kimi, longer tool description | 1 | 0 | 3/4 | 1.67723 |
| Grok, longer tool description | 1 | 0 | 4/4 | 1.08828 |
| Kimi, final build | 1 | 0 | 3/4 | 1.79551 |

The first trace showed two `except` calls with context and no literal
arguments, followed by a whole-line `read` that exceeded the budget.
The final build explains exclusions, literal lookups and character
excerpts when that invalid combination occurs. It keeps the existing
tool description. Both experimental sessions used `select` with
`name=columns`. The longer description added 24 tokens with
`o200k_base` on the description alone. It provided no passing Kimi
result, and Grok had already passed at lower cost.

In all three completed follow-ups, the client reported another tool
after the MCP call. Kimi missed the first field on both completed
attempts. Its final run cost **40.07% more** than the original successful
native run. It had no tool errors, so it never saw the new error message.
These attempts cannot establish that the change prevents retries.
For this specific question only the reviewed reader passed on both models
and cost less than their respective native runs.

Run the [fixture](column_sessions.py) offline with the command below.
Add `--run kimi-k3` or `--run grok-4.7` to spend Kiro credits. Use
`--mode native`, `--mode mcp` or `--mode reader` to select one arm.
The benchmark monitors native and MCP chats for 180 seconds and polls
TokenSaver analytics for three failed calls. This guard applies only
to the benchmark. The reader uses the reviewed synthetic prompt and
the CLI's single invocation.

```sh
python3 -B benchmarks/column_sessions.py --binary ./build/tokensaver
```

## Hook path reduction

On December 29, 2026 the production renderer replayed 27 console captures.
The measured output includes actual recall hints, line endings and exit
messages. For Go's JSON event stream, the baseline is reconstructed verbose
console text. ShellCheck uses explicit tty format to match the captured input.
The test uses the built-in registry and a private temporary recall directory.
It neither executes the captured commands nor calls a model.

**483,145 input bytes → 247,100 returned bytes** across all captures, a
weighted reduction of **48.9%**. Nine outputs passed through unchanged.
The earlier filters returned 243,864 bytes (49.5% less than raw). The
independently written replacements retain more directory and state refresh
details for Make and Terraform. They also compact padding in process
listings. At that stage, keeping the dry run intact cost nine extra
tokens with opt-in packing. The [current packing replay](#opt-in-command-packing)
also covers the dry run using a reversible table.
These are output bytes. Session tokens, follow-up calls, answer quality and
billing require separate measurements.

Regenerate the table with `go test ./cmd/tokensaver -run TestHookPathReductionTable -update`.

<!-- BEGIN GENERATED: hook-path table -->
| Command | Path | Raw bytes | Returned bytes | Change |
| --- | --- | ---: | ---: | ---: |
| `df -h` | df | 4380 | 4065 | -7.2% |
| `make` | make | 11360 | 10251 | -9.8% |
| `ps aux` | ps | 9073 | 8044 | -11.3% |
| `shellcheck --format=tty scripts/*.sh` | shellcheck | 7552 | 7541 | -0.1% |
| `terraform plan` | terraform-plan | 4996 | 3726 | -25.4% |
| `du -ah dutree` | raw | 11662 | 11662 | +0.0% |
| `eslint violations*.js` | eslint | 155696 | 14879 | -90.4% |
| `gcc -Wall -Wextra -c warn.c` | cc | 16048 | 1266 | -92.1% |
| `jq -c '.users[] \| {name, email, bio, tags}' users.json` | raw | 76580 | 76580 | +0.0% |
| `rsync -av --dry-run dutree/ dst/` | raw | 6919 | 6919 | +0.0% |
| `systemctl status containerd` | raw | 9087 | 9087 | +0.0% |
| `tsc` | tsc | 10600 | 1710 | -83.9% |
| `cargo build` | raw | 10552 | 10552 | +0.0% |
| `docker ps` | docker-ps | 10100 | 3798 | -62.4% |
| `git diff` | git-diff | 14889 | 886 | -94.0% |
| `git log` | git-log | 11913 | 4317 | -63.8% |
| `git status` | raw | 506 | 506 | +0.0% |
| `go test -v ./...` | go-test | 13547 | 270 | -98.0% |
| `grep -rn handleRequest src` | grep | 33784 | 25726 | -23.9% |
| `kubectl get pods` | raw | 8274 | 8274 | +0.0% |
| `kubectl describe pod shop-api-7d9f8c6b5-x2abc` | kubectl-describe | 2963 | 1813 | -38.8% |
| `ls -la` | raw | 22211 | 22211 | +0.0% |
| `tree` | tree | 4885 | 1660 | -66.0% |
| `npm audit` | npm-audit | 639 | 441 | -31.0% |
| `npm install` | raw | 8134 | 8134 | +0.0% |
| `pip list` | pip-list | 8461 | 3798 | -55.1% |
| `pytest` | pytest | 8334 | 80 | -99.0% |
<!-- END GENERATED: hook-path table -->

## Interpretation and reproduction

The starting prompt was about 31,000 tokens on this installation. Repeated
cached context counts toward the input totals. Provider cache warmth varied
substantially, so these are neither billable-token savings nor a prediction
for another model or project. Tool-output byte counts alone cannot measure
this. The lookup runs used development builds of v0.2. The final build also
handles long matching lines and Go file locations without column numbers.

To repeat the nine file lookup trials with the current binary, use Python 3.9+
and an authenticated OpenCode installation. This invokes the provider and may
incur charges. The runner leaves MCP shell disabled for these read-only trials.
The original tests exposed all four tools. Tool discovery overhead can vary.
The current harness asks for the merged `condense` tool. Exclude trials
with `route_matches: false`. Inspect the recorded calls and answers as well.
Tool-name and code matching can miss dynamic or indirect invocations.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 benchmarks/opencode.py --model subq/subq-savant-1.4 --methods builtin discover direct --run > /tmp/tokensaver-results.jsonl
```

## Codex CLI and Claude Code

On December 18, 2026, I tested tokensaver 0.2.0 in Codex CLI 0.169.0 and
Claude Code 2.1.341 (`--model sonnet --effort low`, resolved to
`claude-sonnet-5-5`). These were CLI tests only. Each cell represents a fresh
session. Counts include cached input. Compare methods within each row.

| Client and task | Built-in input | MCP input | Change |
| --- | ---: | ---: | ---: |
| Codex CLI, three lookups | 44,066 | 66,497 | +50.9% |
| Codex CLI, Go diagnosis | 53,236 | 66,858 | +25.6% |
| Claude Code, three lookups | 10,222 | 11,446 | +12.0% |
| Claude Code, Go diagnosis | 27,320 | 10,828 | −60.4% |

The lookup prompt combined all three fixtures above. Codex used one ripgrep
command and Claude used three Grep calls. Each MCP run used three
`condensed_read` calls with literal matches. All three answers were correct in
each completed run. Prefer built-in search for known strings.

For the Go diagnosis, Codex used one cat command and Claude used two Read
calls. The MCP runs used two `condensed_read` calls with `max_lines: 40`.
All four answers identified the same failing subtest. I applied the four
proposed return statements in separate temporary packages and ran
`go test -count=1 -v`. All 420 subtests passed in each package.

Codex reported 21,916 cached input tokens for the built-in Go run and 44,114
for MCP. Subtracting those from the totals gives 31,320 and 22,744 uncached
input tokens, a 27.4% reduction. More cached context can raise the total even
when less new text enters the model. These observations do not establish a
billing difference or a typical savings rate.

### Noninteractive permissions

The initial Codex run discovered the tools but rejected the calls because
`codex exec` could not prompt. I repeated it with a per-invocation
[per-tool approval setting](https://developers.openai.com/codex/config-reference/)
for the read tool only. The failed attempt is excluded from the table.
For a dedicated test directory with trusted contents, the invocation was
equivalent to the following.

```sh
codex exec --ephemeral --json -s read-only --skip-git-repo-check -C /absolute/fixtures \
  -c 'mcp_servers.tokensaver.command="/absolute/path/to/tokensaver"' \
  -c 'mcp_servers.tokensaver.args=["serve","--root","/absolute/fixtures"]' \
  -c 'mcp_servers.tokensaver.tools.condensed_read.approval_mode="approve"' \
  'Use tokensaver condensed_read with match invoice_region on settings.txt.'
```

Claude used a temporary `--strict-mcp-config --mcp-config` registration and
`--allowedTools mcp__tokensaver__condensed_read`. Neither CLI enabled MCP
shell tools or used persistent client configuration changes.

## Codex follow-up with tokensaver 0.3.0

I reused the same Codex CLI 0.169.0 fixtures and the earlier built-in
baselines. The new runs used ephemeral, read-only sessions. These counts
include cache reads. The observed differences are workload-specific and
include variation in prompts and tool choices.

| Method | Three lookups | Go diagnosis |
| --- | ---: | ---: |
| Previous built-in baseline | 44,066 | 53,236 |
| Previous separate MCP calls | 66,497 | 66,858 |
| One MCP batch_read call | 66,530 | 66,914 |
| One explicit shell command with tokensaver read | — | 44,232 |
| First project instruction draft | 44,572 | 44,376 |
| Final project instructions | 44,214 | 44,370 |

Batching reduced the number of visible MCP calls but did not reduce total
Codex input in these trials. The CLI path reduced Go diagnosis input by
16.9% against the original cat baseline. Project instructions alone also
worked for diagnosis. On the exact search the first draft caused Codex to
run both tokensaver and rg, so I clarified when to use each.

The guided trials placed the binary on PATH and a short AGENTS.md in the
temporary project. The prompts asked for the three exact lines or the
failing subtest and corrected Go return statement without naming a tool.

With the [final instructions](../examples/codex/AGENTS.md), Codex ran only
rg for the exact search (+0.34% total input against baseline) and selected
`tokensaver read --max-lines 40 test.log price.go` for diagnosis (−16.65%).
All lookup answers matched the fixtures. Each proposed Go fix from the
follow-up passed all 420 subtests when applied in a temporary copy.

## Compact Go progress in 0.4.0

I repeated the guided Codex CLI tasks with the same fixtures and prompts.
The [sample instructions](../examples/codex/AGENTS.md) now specify
`--compact --quiet`. On the debugging task, Codex used a single
`tokensaver read --compact --quiet --max-lines 40 test.log price.go` call.

| Debugging measure | 0.3.0 guided | 0.4.0 guided |
| --- | ---: | ---: |
| Captured command output, bytes | 875 | 499 |
| Input tokens including cache | 44,370 | 44,286 |
| Output tokens | 72 | 76 |

The 43% smaller tool response coincided with 84 fewer input tokens (0.19%).
The new result was 16.81% below the original 53,236-token cat baseline.
These are single observations. Prompt cache reuse varied, so the small
incremental change could be normal run-to-run variation. Codex again identified
`TestCharge/cart211` and the corrected statement passed all 420 subtests.
The three exact lookups used only rg, returned all expected lines and took
44,223 input tokens versus 44,214 previously.

## Adaptive reads and incremental checks in 0.5.0

I reran both guided Codex CLI fixtures with `--adaptive` in place of
`--compact`. Codex used a single shell read for diagnosis, again found
`TestCharge/cart211` and provided a fix that passed all 420 subtests.
It used 44,286 input tokens including cache, identical to the 0.4.0 run.
The three exact lookups used only rg, all answered correctly at 44,225
input tokens, two more than the previous run. These two trials show no
additional session-level savings.

In a separate local CLI test, a 150-function Go file occupied 5,154 bytes.
The first JSON snapshot used 5,395 bytes. The unchanged result used 97 bytes
and a one-line change used 233 bytes. Applying the edit reproduced the
new file byte for byte. Looking up the changed function with source used
66 bytes. These are response sizes, not measured model token savings.
The first read costs more than plain text, so snapshots make sense for
repeated access with a retained base.

The test suite also reconstructs 5,000 deterministic randomized pairs with
repeated lines, CRLF, Unicode and missing final newlines. It exercises
same-size rewrites with a restored timestamp, missing or invalid cache
bases, duplicate declarations, diagnostic context and output-budget errors.

## ZCode Desktop 4.1.2 and tokensaver 0.6.0

Tested the bundled 0.18.3 agent with MiniMax-M3.1-Flash in fresh
`--surface desktop --mode plan` sessions, outside the open GUI chat.
The harness used a byte-identical copy of the bundled script with links
to the packaged provider and plugin directories for standalone startup.
Each Go task asked for the failing subtest and corrected return statement
from the same 420-case log and source file. One run per path.

| Requested path | Total input including cache reads | Cache reads | Output | Observed behavior |
| --- | ---: | ---: | ---: | --- |
| Built-in Read | 203,723 | 96,704 | 2,553 | Two reads |
| tokensaver MCP | 870,512 | 752,384 | 8,348 | Fell back to Read and Glob |
| tokensaver CLI via Bash | 727,136 | 615,936 | 3,606 | Permission denials and three native reads |

All three identified TestCharge/cart211 and proposed
`return items*cents + fee`. Applying that expression passed all 420 cases.
The MCP attempt also produced extra explanation despite the two-line request.
The totals measure the cost of these attempts, including retries. Neither
tokensaver attempt establishes a clean comparison of tool efficiency.

Project configuration in `.zcode/config.json` increased the configured
server count from seven to eight. ZCode attempted seven connections and
omitted tokensaver. Setting `enabled` explicitly, starting in the fixture
directory and disabling native reads still yielded UNAVAILABLE. The .NET
agent task timed out after 100 seconds. Setup probes, the unavailable retry
and the timeout are excluded from the table. In prompt mode, avoid sending
`/mcp list` as a model prompt. It triggered model calls and file searches.
Check the actual connection and tool events before benchmarking.

A separate stdio client using the same server command with
`serve --root <fixture> --no-cache --inspect` discovered four tools.
`inspect_log` reduced the Go log from 29,578 to 386 bytes while retaining
the failing case. Diagnostic mode preserved CS0103, quantity and (5,29).
`repo_symbols` returned the Go charge function and the exact Razor
Increment method. These checks verify the server independently of ZCode.

## Linux tray and HTTP smoke tests in 0.7.0

The Linux tray registered on the KDE session bus. Eight workers made 40
reads against two roots containing different text at the same path.
All returned the correct project data. Removing one registration returned
HTTP 401 on its next request and the second project continued working.
The stdio bridge initialized, listed four tools and read a file via the
shared server. These are transport checks. No model usage was measured.

In a temporary home Claude Code reported Connected for the authenticated
HTTP server after user-scope registration. A project file alone required
approval. Codex CLI listed the HTTP configuration. OpenCode 2.4.6
debug config loaded the HTTP settings, but standalone MCP listing reported
no servers for generated profiles and for an entry created by its own
add command. Manual ZCode import and the Claude Desktop GUI remain
unverified. A listed configuration alone does not demonstrate a tool call.

## Hook path verification in 0.9.0

On December 19, 2026, three checks covered the hook path that earlier sections
did not measure.

**Live Vibe session.** With `tokensaver init --agent vibe` installed, a real
Vibe Desktop session that ran a shell command produced a recall entry whose
stored command shows the rewrite fired: the raw output was saved and the agent
received the condensed form. The entry was deleted after the check. Vibe took
the rewrite without a permission decision, as documented in
[docs/agents.md](../docs/agents.md).

**Stress suite.** A dedicated Go test suite exercises hostile hook stdin,
oversized payloads, parallel runs, giant single lines, broken env limits, the
10 MiB filter-path boundary, recall store failure, stdin flow-through and
rewrite edge cases (UTF-8, heredocs, process substitution, negation, brace
expansion). All pass on Linux; shell-based cases skip on Windows.

**Historical results.** Earlier fixture numbers used a separate approximation
of the runner. The table above supersedes those figures. The following local
totals predate fixes to original byte counts and exclusions for report formats.

**Local analytics aggregate.** After several days of real use across the MCP
and hook paths, 136 recorded events show 1,800,964 raw bytes condensed to
99,216 returned bytes (−94.5%). By tool: `condensed_shell` −97.3% (7 calls),
`run` −84.3% (102 calls), `condensed_read` −71.6% (27 calls). This is a
workload-specific sample from one machine, not a benchmark.

**MCP context overhead.** The same day, the nine separate tool definitions
(which earlier sections measured as the discovery cost behind the Codex
+50.9% lookup result) were merged into one `condense` tool with an `op`
selector. A `tools/list` over the full server then serialized to 1,370 bytes
(roughly 350 tokens), down from 6,254 bytes across nine tools (−78%). The
per-session fixed cost that made small MCP tasks net-negative is now about a
fifth of what it was; the `TestToolsListContextBudget` test fails if a future
change pushes the definition past a 1,500-byte budget. Analytics labels are
unchanged, so recorded events remain comparable across the merge.

## Output evidence fixes

Offline replay, no model calls. The complete checks
(`holdout-exhaustive-after-fixes.json`) preserve every record in 20 of 20
synthetic cases, up from 14 of 20 (`holdout-exhaustive.json`). Nine of the 20
return the raw output and test no reducer. The six fixed
cases return more bytes:

| Case | View bytes before | After |
| --- | ---: | ---: |
| diff-edits | 1,619 | 2,053 |
| diff-renames-deletions | 2,928 | 2,988 |
| go-build-errors | 6,233 | 6,586 |
| cargo-errors | 829 | 998 |
| go-test-failures | 494 | 548 |
| docker-ps | 1,774 | 2,363 |

The [frozen verbose suite](VERBOSE.md) passes its checks; returned o200k_base
tokens went from 2,836 to 2,828 (development) and 6,533 to 6,525 (validation).
The sampled holdout rerun, including its one format-only miss, is in
[SUITE.md](SUITE.md#layer-b-holdouts).
