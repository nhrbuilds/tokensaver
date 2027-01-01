# Verbose output benchmark

This benchmark answers a narrow question. How many tokens would the command
renderer return for a large, repetitive tool result, and can we still recover
the evidence? The [full table](VERBOSE.md) includes every case. The
[27-command comparison](RESULTS.md#hook-path-reduction) covers a broader mix
and measures bytes. [Live OpenCode lookups](RESULTS.md#opencode-free-models)
measure session input on different tasks.

## Offline MCP checks for v1.0.0

The [synthetic corpus](../internal/server/testdata/mcp-replay.json) contains
64 examples. For 31 unambiguous variants the reply must match the canonical
call, including any expected refusal. The other 33 exercise unchanged behavior.
A separate [preservation file](../internal/server/testdata/v1-preservation.json)
checks 31 replies and analytics categories across the default, inspect and
focus profiles. Run the offline checks from the repository root with
`go test -v ./internal/server -run 'TestReplay|TestV1Preservation|TestToolsListSizesByProfile'`.

The table measures the JSON encoding of the single advertised tool definition
before and after the context-unit descriptions and schema changes. The last
column estimates tokens as bytes divided by four, rounded to the nearest
whole token. It excludes the rest of the protocol and the agent prompt.

| Profile | Earlier bytes | v1.0.0 bytes | Estimated tokens |
| --- | ---: | ---: | ---: |
| Default | 633 | 595 | 149 |
| Inspect | 1,425 | 1,307 | 327 |
| Inspect with shell | 1,499 | 1,372 | 343 |
| Focus | 596 | 558 | 140 |
| Batch only | 966 | 892 | 223 |

Live failure rates for this build are unmeasured. The historical 170/404
failed calls came from a separate OpenCode study. These examples cannot
be used to infer how frequently agents make the same errors.

## Reading the historical results

See the [current replay](VERBOSE.md) for the latest renderer. On 32 validation
cases it returns 6,525 o200k_base tokens (97.95% reduction) and 6,121
cl100k_base tokens (98.07%). The dated totals below describe the earlier
renderer. These are output measurements, separate from agent sessions.

## December 29, 2026

**Release decision pending.** The output targets passed. The live comparison
stopped at a provider limit. The measurements below do not establish accuracy
parity, typical coding-session savings or a billing reduction.

| Validation workload | Cases | Original tokens | Returned tokens | Reduction using o200k_base |
|---|---:|---:|---:|---:|
| Failed TypeScript, C and C++ builds | 8 | 87,560 | 2,100 | 97.60% |
| Go, pytest and unittest failures | 8 | 73,330 | 1,590 | 97.83% |
| Application logs | 8 | 62,593 | 1,041 | 98.34% |
| Git diffs | 8 | 94,144 | 1,802 | 98.09% |
| **All validation cases** | **32** | **317,627** | **6,533** | **97.94%** |

The median reduction was 97.80%. With cl100k_base, 316,843 tokens became
6,129, a 98.07% aggregate reduction with a 97.84% median. All 32 validation
cases saved at least 95% under both encodings. All 48 captures passed the
evidence checks.

The previous run saved 92.00% with o200k_base. We inspected the two
unchanged validation logs and added exact arithmetic steps to the renderer.
The two cases contain synthetic customer numbers and totals that increase
at different constant rates. The checker now independently expands every
step and verifies the original lines in order. Treat these figures as a
regression benchmark. A fresh holdout is needed for a generalization claim.

## What this measures

* [Generated workloads](capture.py) produced real compiler, test and Git
  output. Python logging produced the application feed replayed through the
  Docker logs path. No Docker daemon or model is needed for replay.
* The [manifest](verbose/manifest.json) freezes command arguments, exit status,
  split and SHA-256 per gzip capture. In each family cases 00–03 are for
  development and 04–11 for validation. Each has at least 4,000 o200k_base
  tokens. The two splits share generators. They are synthetic variations,
  so real repositories with unrelated errors, timestamps or irregular edits
  may compress much less. Keep the frozen files when changing the renderer.
* [Replay](replay/main.go) runs the production command renderer with built-in
  filters, 8,000 characters, 200 lines and a temporary recall store. It never
  executes a captured command. Go test uses the original console text rebuilt
  from the JSON event stream. The denominator excludes the JSON transport.
* [Measurement](measure.py) counts original and returned text separately,
  including recall hints and exit messages. Only the random 12-character ID
  is replaced with a fixed ID. Aggregate savings are one minus total returned
  tokens divided by total original tokens. The median weights each case equally.
  The JSON report includes elapsed microseconds and allocated bytes per
  renderer call. These vary with the host and exclude the tokenizer.
* An independent check expands repeat blocks and compares lines in order for
  logs, diffs, unittest and GCC/G++ reports. For TypeScript it compares the
  multiset of locations, codes and messages. For Go it checks failure records,
  source diagnostics and counts. For pytest it compares the failure body
  and short summary. Every compact response must also retrieve the matching
  original bytes and exit status from recall. The fixtures contain no secrets.
  Production recall can redact sensitive text.
* These checks cover the evidence in the fixtures. They cannot prove a model
  will interpret a range correctly or that an unfamiliar tool format is safe.
  Use exact reads or recall whenever the diagnosis depends on omitted context.

## Retry telemetry contract v2

[telemetry.py](telemetry.py) defines the fields every session runner records
(`mcp_telemetry_version` is 2).

| Field | Meaning |
| --- | --- |
| `mcp_calls`, `mcp_errors` | calls, and calls that failed |
| `mcp_failures` | failed calls by category |
| `mcp_repeats` | all calls repeating an earlier tool and arguments |
| `mcp_repeat_failures` | failed calls whose identical earlier call also failed |
| `mcp_repeated_successes` | repeated calls that succeeded; the earlier outcome may differ |
| `mcp_followup_successes` | successes after a failure of the same operation; recovery is not proven |

An unavailable measurement is left out and reads as unknown, never as zero.
The last three fields are recorded only when the analytics report's
`telemetry_calls` covers all its `calls`.

Present counters must be nonnegative integers, and booleans are rejected.
`mcp_calls`, `mcp_errors` and `mcp_failures` are required. These invariants
apply to the values present:

- `errors <= calls` and `repeats <= calls`
- `repeat_failures <= min(errors, repeats)`
- `repeated_successes <= min(calls - errors, repeats)`
- `repeat_failures + repeated_successes <= repeats`
- `followup_successes <= min(errors, calls - errors)`
- the `mcp_failures` counts add up to `errors`

Release qualification also requires version 2 and `mcp_repeats`. Rows without
a version remain readable. In rows from the interim runner, where
`mcp_repeats` held only repeated failures, the all-repeat count reads as
unknown. `kiro_sessions.py` counts client tool names and is outside the
contract.

## Complete and sampled holdouts

A **sampled** check looks only for hand-picked facts. "0 lost facts" from such
a check does not show that everything was kept. The `holdout*.json` recordings
other than `holdout-exhaustive*.json` are sampled.

A **complete** check decodes the returned view back into records and requires
the expected list, in order and with the same multiplicity, with every line of
the view parsed. [holdout_exhaustive.py](holdout_exhaustive.py) runs these
checks on synthetic cases and records them in
[holdout-exhaustive-after-fixes.json](holdout-exhaustive-after-fixes.json); 20 of
20 are complete, 9 of them as raw passthrough. The recording carries a digest of
the reducer sources and cases; when it no longer matches, the release target is
unverified until the replay is recorded again. [holdout-exhaustive.json](holdout-exhaustive.json) is the
earlier recording with 14 of 20. Only
complete checks feed the evidence preservation release target.

## Whole-session accounting

Recorded session rows come in two shapes, and [session_cost.py](session_cost.py)
brings both to one complete-session total:

- Codex-shaped rows (`workflows.json`, `standalone.json`, `focus-sessions.json`)
  record `input` (including cached reads), `cache_read`, `cache_write`,
  `output`, `reasoning` and `total = input + output`. Codex reports
  reasoning inside `output`, so the complete total never adds it again.
  Cached and uncached input are reported separately as `cache_read` and
  `input - cache_read`.
- OpenCode-shaped rows (`opencode-subq-*.json`) record
  `input_including_cache`, `input_uncached`, `output` and `reasoning` with no
  recorded total. Reasoning is reported separately and outside `output`, so
  the complete session adds it once:
  `input_including_cache + output + reasoning`.

Failed attempts and follow-up calls are already inside the client's input and
output totals; the module reports the recorded failure and repeat counts
beside the total and never adds them on top. What a client counts as input
includes the session's system and agent instructions, MCP tool definitions,
user prompts and tool traffic; no recorded row can split those parts, so
fixed overhead is measured separately. The serialized `condense` tool
definition, checked by `TestToolsListSizesByProfile`, is 633 bytes by
default, 1425 with `--inspect`, 1499 with `--inspect --allow-shell`, 596 in
focus mode and 966 with `--batch-only`.

## Reproduce from the repository root

Use Python 3.11 or newer in a virtual environment and the Go version in
`go.mod`. The first run downloads tokenizer data. The application binary has
no Python dependency.

```sh
python3 -m pip install -r benchmarks/requirements.txt
python3 -m unittest discover -s benchmarks
python3 benchmarks/measure.py --suite development
python3 benchmarks/measure.py > /tmp/tokensaver-verbose.md
diff -u benchmarks/VERBOSE.md /tmp/tokensaver-verbose.md
python3 benchmarks/measure.py --format json > /tmp/tokensaver-output.json
```

To create a separate corpus, run `python3 benchmarks/capture.py NEW_DIRECTORY`
with Git, Go, tsc, gcc, g++ and pytest installed. Tool versions, timings and
paths can change the captures. Review and version a new manifest separately.

## Paired OpenCode study

The [runner](sessions.py) uses temporary profiles and projects, the two
explicit OpenCode model IDs in the script and a shuffled, fixed schedule.
It requests 24 tasks × 3 repeats × 2 models × 2 configurations, or 288 sessions.
Each pair has the same task. The enabled side adds the local MCP server and a
short optional usage hint. Native tools remain available. The experiment
measures tool choice and retrieval, separate from the command replay.

Modern recordings carry provenance for the tested binary, benchmark scripts
(including the OpenCode invocation and usage parser and the pinned benchmark
requirements), task fixtures and prompts. Each trial snapshots the fixture
before and after the agent runs and rejects a changed or missing file, added
file or replaced type; grading that legitimately edits billing.py runs after
that comparison.

### Fixture integrity

A trial counts as clean only when all of these hold, in both arms:

- `fixture_verified` is `true`.
- `fixture_changes` is present and is an empty list.
- `fixture_modified` is absent or `false`.
- `failure` is neither `fixture_modified` nor `fixture_unverified`.

A path that either snapshot cannot read or determine is listed in
`fixture_unverifiable`. Such a trial fails as `fixture_unverified` and is not
graded, because two unreadable snapshots compare equal without proving
anything. Disqualified rows keep their usage, answer and failure details.
Older recordings without these fields stay readable and cannot qualify for
release.

The ten workflow families are test fixes, compiler diagnosis, logs, diffs,
TypeScript navigation, Go refactor planning, JSON configuration, documentation
lookup, feature implementation and small-file reads. Test fixes and builds
have four tasks each. The others have two each. These are synthetic tasks.
Their distribution does not establish the share of all work people do with
coding agents. They do not measure long-running edits or browser automation.

Six tasks ask for a corrected or new return statement. The grader parses and
compiles the proposal and checks its arithmetic on 16 inputs in a restricted
interpreter. It never executes model code. Other tasks check specific facts.
Formatting and correctness are scored separately. Both arms use temporary
profiles. The runner checks successful per-project calls in temporary
TokenSaver analytics, which disappear with the profile. This confirms use
but cannot show whether a model relied on the result.

The [initial OpenCode 2.4.6 pilot](opencode-pilot.csv) recorded five answers and four failed requests
before stopping. A follow-up check returned HTTP 429 `provider.free-limit`.
The first grader rejected all five answers for extra text or a Markdown fence.
Review found the expected facts or fix in each. The grader now separates those
cases and the runner records the entire in-flight group before stopping.
This incomplete pilot is excluded from comparisons. No paid fallback was used.

Native comparisons keep native grep, targeted reads and other efficient
built-in tools; the optimized arm is never compared against an artificially
expensive full-file baseline. Every follow-up call and all of its tokens are
included in both arms.

The following commands **send synthetic prompts to the provider**. Check model
availability and pricing first. Only run after quota is available. Use a fresh
results file for each full run. CI only replays frozen data.

```sh
go build -o ./build/ ./cmd/tokensaver
python3 benchmarks/sessions.py --binary ./build/tokensaver --run > benchmarks/trials.jsonl
python3 benchmarks/compare.py /tmp/tokensaver-output.json benchmarks/trials.jsonl
```

### Workflow coverage

`workflow_coverage.py` scores the recorded paired runs with the plan's
workflow weights and a separate definition of a successful optimization: the
enabled answer passed, kept the requested output format, was prepared by
TokenSaver and used fewer total session tokens. It reports technical support
from `COVERAGE.md`, agent adoption, completion, tasks at 90% or better and
tasks consuming more tokens separately; a routing recommendation is never
counted as a saving. `savings.py` holds the saving formulas themselves —
aggregate, per-task, the median of per-task savings, the 90% frequency, the
accuracy regression rate, the negative-saving frequency and the
answer-output-only theoretical upper bound — and rejects a zero denominator
instead of inventing a value.

Release coverage is each recorded family's task success rate times its planned
weight, summed over the total planned weight. Unrecorded weight earns nothing.
The useful workflow coverage target uses this figure (59.5% on the current
historical recording). Family presence, which counts a family's full weight
after one success (82.0%), is descriptive only. Correctness-preserving savings
charges each unsuccessful pair the larger of its two totals. The upper bound
removes only answer output, and the report marks each token component as
measured or not recorded without estimating the missing ones.
`WORKFLOW_COVERAGE.md` is the generated report and
`test_workflow_coverage.py` and `test_savings.py` keep it current.

### Release targets

`release_targets.py` compares the plan's exact public-release targets — the
table in `RELEASE_TARGETS.md` — against recorded evidence and marks each one
met, not met or unverified. Targets are never weakened; a target that current
evidence does not reach is reported as not met with the observed result and
the technical limitation. `test_release_targets.py` pins the thresholds and
the status of every row.

### Acceptance criteria

The [comparison](compare.py) checks all four conditions.

1. **Output fidelity and reduction.** Both encodings must save at least
   90% in aggregate and at the median, with 26 of 32 validation cases
   at 90% or better. Every capture must pass the evidence checks.
2. **Workflow coverage.** At least nine of ten families must benefit.
   Each task in a covered family must show a win in at least two of three
   repeats on **each** model. A win requires two correct answers, a
   successful TokenSaver call and fewer total tokens in the enabled arm.
3. **Overall savings.** Total tokens in the enabled sessions must be at
   most one tenth of the native baseline. Sum input including cache reads
   and writes, output and separately reported reasoning across all steps.
   Include mixed tool use, follow-ups and expensive outliers. The report
   also gives input-only reduction and a theoretical ceiling obtained by
   retaining just the first input of each enabled session. Even that
   ceiling can fall below 90%. This is a token metric, independent of pricing.
4. **Quality.** All enabled answers must pass. A paired regression in
   correctness or requested formatting fails the comparison. Missing,
   duplicate, failed, unmetered or contaminated baseline trials cannot pass.

`compare.release_gate` reports each requirement in an `acceptance` map:
every session completes, valid metering (including telemetry contract v2), clean
fixtures, verified provenance, nine of ten
families, two of three repeats per task and model, winning sessions successfully
use TokenSaver, enabled answers pass, no accuracy or format regression, overall
savings of at least 90%, and both tokenizers passing the offline checks. A
cheaper correct session that did not use TokenSaver is not a win and rejects
the gate. The release study accepts only `standard` rows; experimental arms
such as `preload`, `focus` or `optional` are rejected. `test_release_gate.py`
breaks one requirement at a time in a valid 288-session recording and proves
the gate refuses each one.

The earlier 12-task pilot lacks the new measurements and must stay separate.
A passing suite would describe this task mix and these models only.
