# Worked examples

[Quick start](../README.md) · [Tool reference](reference.md) · [Command support](commands.md)

The examples use the source build from the repository root. If you installed the CLI on your PATH, substitute `tokensaver` for `./build/tokensaver`.

## Ask a focused question without MCP

For a single question, try the [reviewed CLI workflow](reference.md#review-and-send-one-request).
Run this in the repository to inspect the prompt locally.

```sh
./build/tokensaver ask codex --preview --task "Which version of Go does go.mod require?"
```

Replace `codex` with `claude` for Claude Code, `opencode` for OpenCode, or
`kimi-k3` or `grok-4.7` for Kiro CLI. Remove `--preview` in a terminal to review and type `send` if
the evidence is complete and safe to share. The chosen provider receives the reviewed prompt. Some clients use paid quota.
The client runs with shorter instructions and limited tools. Use your regular agent when it needs more context.

Already have a short test result or a search summary? Pipe it into
[`ask --evidence-stdin`](reference.md#ask-about-terminal-output)
to preview a question with just that evidence.

```sh
./build/tokensaver locate --summary --path internal 'ReadSource(' 'SelectValues(' |
  ./build/tokensaver ask claude --evidence-stdin --preview --task 'Which files mention both names?'
```

For a known line format, [capture the fields locally](reference.md#capture-fields-from-a-unique-line)
without spending a model request. The command below returns
`[{"line":2,"values":["007","42"]}]` and fails if either field is
missing or two lines match.

```sh
printf 'starting\njob=007 elapsed_ms=42\n' |
  ./build/tokensaver select --capture 'job=([0-9]+) elapsed_ms=([0-9]+)' -
```

The [OpenCode reader](reference.md#opencode-reader) runs in a temporary
profile with tools disabled. It requests DeepSeek V4.1 Flash Free by default.
For MiMo, use `./build/tokensaver ask opencode --model opencode/mimo-v2.6-flash-free --preview --task "Which Go version does go.mod require?"`.
If the free quota runs out, the request stops.

If a model retries a long line, prepare the [excerpts locally](reference.md#find-text-in-long-lines).
This [worked with Kimi and Grok](../benchmarks/RESULTS.md#kiro-cli-on-one-minified-file)
on a single lookup where Kimi repeatedly failed to use MCP.

```sh
./build/tokensaver ask kimi-k3 --preview --file dist/bundle.js --match 'throw ' \
  --columns 80 --task "Which error messages follow these throw statements?"
```

For several short questions in one project, [review a batch](reference.md#review-several-questions-together).
Codex returns each answer with excerpts from its evidence. Claude Code,
OpenCode and Kiro return a list of answers. Both previews below stay local.

```sh
./build/tokensaver ask codex --preview --review-json \
  --task "What is the module name in go.mod?" \
  --task "Which Go version does go.mod require?"

./build/tokensaver ask claude --preview --answers-json \
  --task "What is the module name in go.mod?" \
  --task "Which Go version does go.mod require?"
```

Check each answer against the draft. TokenSaver checks whether the quoted
text appears in the selected evidence. It can’t verify the conclusion.

Use `brief --auto` to put relevant code directly in your first prompt.
Mention project files, a location like `src/cart.ts:42` or one distinctive
identifier like `calculateTotal`. The agent can still fetch missing context.
For ongoing work across an unfamiliar codebase,
[connect the MCP server](../README.md#connect-an-agent) so the agent can choose what to inspect.

To inspect a function, include its name and path. For example, try
`./build/tokensaver brief --auto --task "Explain quoteEvidence in internal/server/brief.go"`.
For large files the draft can include the declaration and other lines
mentioning that name. Check surrounding code before changing behavior.
If you don't know the path, try `./build/tokensaver brief --auto --task "Explain quoteEvidence"`.
For just the matching lines and enclosing names, ask “Where is quoteEvidence called?”

To compare functions in different files, put each name next to its path.
The [same question works over MCP](reference.md#compare-implementations-and-locate-callers).

```sh
./build/tokensaver brief --auto --task 'Compare ScopeRanges in internal/inspect/scope.go and CallerRanges in internal/inspect/focus.go.'
```

When a function delegates work, ask “Explain calculateTotal and its helpers”
with `--auto`. To control how far to follow calls, try this in the repository.

```sh
./build/tokensaver brief --root internal/inspect --related Related --lang go --depth 1 \
  --task "How does the search avoid cycles?"
```

Check imports and receivers before relying on a match. [Helper lookup](reference.md#trace-a-function-and-its-helpers)
can include unrelated functions with the same name and miss indirect calls.

Try this from the repository root in Bash or Zsh. It only prints a draft.

```sh
prompt=$(./build/tokensaver brief --auto --agent codex --task "Which limit controls the number of files in internal/server/batch.go?") &&
  printf '%s\n' "$prompt"
```

Use `--agent claude` or `--agent opencode` for those clients. The flag only
chooses prompt wording. Review the draft for private data and missing context.
Paste it into a desktop chat, or choose
one of these commands to send it through a logged-in CLI.

```sh
printf '%s\n' "$prompt" | codex exec -
printf '%s\n' "$prompt" | claude -p --model sonnet
```

For a self-contained request, `tokensaver config standalone --output standalone.sh`
exports an optional shell helper for Codex CLI and Claude Code. Exporting
it is local. Running it sends a reviewed prompt to your client with shorter
instructions and fewer tools. Read the [usage guide and limitations](reference.md#one-standalone-request-with-codex-or-claude-code)
before trying it. Keep your usual setup for tasks that need project settings
or further investigation. If a question asks for a triggering input and
the result of that same branch, use the helper’s optional `pair` mode.
For a general default or several possible paths, use `read`.

### Debug a failure from a log

If you trust the log, let TokenSaver look up source lines from the stack
trace. You only need to name the log.

```sh
./build/tokensaver brief --auto --follow-locations --task "Why did run.log fail?"
```

For MCP with `--inspect`, ask the agent to call `condense` with
`{"op":"brief","task":"Why did run.log fail?","source":true}`.
Following locations is off by default because a log can direct the reader
to other project files. Review the draft for private data and check that
the source still matches the failed build. See [supported locations](reference.md#follow-log-locations).

For a configuration audit you can name a numbered set of files in one question.

```sh
./build/tokensaver brief --auto --task "Compare top-level dispatch_queue in region0.json through region4.json"
```

### Check a setting

When you know the fields, compare them locally without calling a model.
Put the path after `#` and use `vs` to get both values and an equality check.

```sh
./build/tokensaver select --values 'package.json#/engines/node' vs 'deploy.yaml#/runtime/node'
```

For example, `[{"equal":false,"left":">=20","right":"22"}]` means the
declarations differ. A version can still satisfy a range. Check defaults,
overrides and compatibility separately.

With `--focus` or `--inspect`, an agent can call `condense` with
`{"op":"select","name":"values","args":["package.json#/engines/node","vs","deploy.yaml#/runtime/node"]}`.
See [JSON, YAML, TOML and INI examples](reference.md#read-and-compare-exact-settings)
and [measurements](../benchmarks/RESULTS.md#exact-values-and-comparisons).

### Ask related questions together (experimental)

Repeat `--task` for up to eight independent questions about the same project.
TokenSaver reads each named file once and shares identical evidence across
questions. You can review the draft, then send it as one message.

```sh
./build/tokensaver brief --auto --agent codex \
  --task "Which Go version does go.mod require?" \
  --task "Which MCP library does go.mod use?"
```

Use a separate prompt when one answer depends on a previous edit or test run.
Regenerate the draft after changes. The command fails without printing a
partial prompt if any question cannot be prepared.
For short lookups, add `--one-line` to request one numbered line per answer.
Check each answer against the source. Grouping has caused errors and
unexpected formatting in [CLI tests](../benchmarks/RESULTS.md#grouped-questions).

For a failed test, try `tokensaver brief --test-log run.log src/cart.go`.
For a known setting, try `tokensaver brief --match dispatch_queue region*.json`.
The [brief reference](reference.md#prepare-a-first-prompt) explains what
gets included. Existing MCP registrations stay active unless you disable them
in your client.

### Inspect one change in a saved patch

If a teammate sent you a large `review.diff`, select a file by its exact
Git path. Add `-m` to see just the matching hunks, including their context.

```sh
tokensaver select --change src/cart.ts review.diff
tokensaver select --change src/cart.ts -m calculateTotal review.diff
tokensaver ask claude --preview --task "What changed in review.diff#src/cart.ts?"
```

In an agent, ask it to call `condense` with
`{"op":"select","name":"changes","path":"review.diff","args":["src/cart.ts"]}`.
If you already have the checkout and want one complete file change,
`git diff -- src/cart.ts` is usually cheaper. See [patch selection](reference.md#inspect-a-saved-git-patch)
and [measurements](../benchmarks/RESULTS.md#saved-git-patches).

### Request a reviewable code change

Use `patch` when you know which files need to change. TokenSaver can turn
one model reply into a unified diff for multiple files. It never applies
the diff. For example, from a project containing `cart.py` and `delivery.py`:

```sh
tokensaver patch prompt --task "Make standard delivery free at 5000 cents" cart.py delivery.py
```

Review the prompt. Send it to your agent in read-only mode and save its
JSON reply as `reply.json`. Use the same files in the same order.

```sh
tokensaver patch diff cart.py delivery.py < reply.json
```

To include a new test, put `--create test_delivery.py` before the filenames
in **both** commands and ask for the test in your task. You choose the
paths. TokenSaver prints the diff and leaves the files untouched. See the
[new-file example](reference.md#propose-new-files). In a small
[comparison](../benchmarks/RESULTS.md#new-files-and-mixed-edits), Sonnet
passed all three proposals. For Codex, use the
[structured proposal option](reference.md#structured-proposals-with-codex)
for small, self-contained changes. Keep native tools available for larger
work. Repeat `--task` for up to eight related requests in one proposal.

If you know the function name in a large file, try a local preview.
From this repository, run

```sh
./build/tokensaver ask codex --preview --edit internal/patch/lines.go \
  --within MatchesLine --task "Document how MatchesLine handles empty matches."
```

For Claude Code, replace `codex` with `claude`. Check the listed ranges,
imports and defaults. If anything essential is missing, add read-only
`--context` files or use your agent's normal tools. To send, replace
`--preview` with the printed `--send ID`. Review and test the proposed
diff. [Function selection](reference.md#limit-edits-to-named-functions)
is optional and can include multiple same-named methods. See the
[measured savings and failed proposals](../benchmarks/RESULTS.md#edits-in-large-files).

For the **same replacement everywhere**, you can skip the model and
preview the diff locally. This example keeps `item_cost_net` intact.
It includes matches in strings and comments.

```sh
tokensaver patch replace --word --match item_cost --with unit_price export.py view.ts
```

If the new value comes from a spec, [ask for one mapping](reference.md#replace-the-same-text-everywhere)
with `patch prompt --replace`. Review the scope first. For changes that
depend on the surrounding code, use the regular patch workflow.

For small migrations, start with exact blocks. Codex can also propose
[changes by line number](reference.md#structured-line-edits) for repeated
code or long files. Across three five-file changes, exact blocks passed
all three checks and the two line modes each passed two.
[See results and failures](../benchmarks/RESULTS.md#matched-branches-and-five-file-changes).

Check the diff before applying it and run your tests. A matching patch
can still contain a logic error. See [CLI examples and limits](reference.md#prepare-a-reviewable-patch).

## What the agent can ask for

The MCP server exposes one tool, `condense`, whose `op` argument selects the
operation. Its schema lists the operations enabled for this server. The full
schema is tested against a 1,500-byte budget.

| op | Example use |
| --- | --- |
| `read` | Read a file or list a directory. `match` returns exact matching lines with numbers (`cache: true` reuses the result) |
| `pack` | [Group repeated rows](reference.md#pack-repeated-rows) while keeping named records visible |
| `except` | [Exclude known routine lines](reference.md#exclude-known-routine-lines) while retaining specific records and recognized diagnostics |
| `select` | [Combine literal searches and exact ranges](reference.md#combine-matches-and-line-ranges) or [find duplicate lines](reference.md#find-duplicate-lines) with `name: "duplicates"` |
| `log` | Locate a failing test and nearby diagnostics |
| `symbols` | Retrieve a declaration and its source across [supported languages](reference.md#multilingual-repository-index) |
| `locate` | [Find exact line numbers, counts or excerpts across source files](reference.md#locate-literals-across-source-files) |
| `refs` | Find literal mentions in source files with enclosing declaration names |
| `related` | Trace a function and possible helpers across files, e.g. `{"op":"related","name":"calculateTotal"}` |
| `json` | [Read up to eight exact JSON values](reference.md#source-references-and-structured-data) in one call, e.g. `{"op":"json","path":"package.json","args":["/version","/engines/node"]}` |
| `batch` | Read up to 16 related files in one call |
| `brief` | Select evidence for one question or [numbered questions](reference.md#group-questions), e.g. `{"op":"brief","task":"Explain src/cart.ts:42"}` |
| `snapshot` | Read a file or exact line edits against a stored revision |
| `shell` | Run a command (`--allow-shell`) |
| `analytics` | Report local calls, cache use and estimated savings |

A normal `read` returns the whole text or a budget error. Use `match` for
numbered lines. Add `context: 2` to get two lines on either side of each
hit. Overlapping windows share lines. For a known range use `start_line`
and `end_line` (inclusive). Literal lookups stream files larger
than 8 MiB. A single source line over 8 MiB triggers an error. A batch shares
its budget across the complete response, including labels. The `log` op and the explicit CLI
modes `--adaptive`, `--diagnostics` and `--compact` can omit context.

For a migration, find files containing both old and new API names in one scan.

```sh
tokensaver locate --path src --summary 'queueLater(' 'deferRetry('
```

The equivalent MCP request is
`{"op":"locate","path":"src","name":"summary","args":["queueLater(","deferRetry("]}`.
Omit `--summary` or `name` for matching line numbers. Searches include comments
and strings in supported source files. Hidden paths, symlinks and common
build and dependency directories are skipped by default. For a short lookup
or one small set of per-file counts, native grep is often cheaper.
See the [search comparisons](../benchmarks/RESULTS.md#source-inventories).

If you know the file and need several functions together, try
`tokensaver select --scope -m parseOrder -m saveOrder src/orders.ts` or
`{"op":"select","path":"src/orders.ts","args":["parseOrder","saveOrder"],"source":true}`.
Use a plain range read when you already know the lines. For questions about
runtime values, verify the answer with a test. In our [source lookup trials](../benchmarks/RESULTS.md#combined-source-lookups),
a model made mistakes even with both complete functions available.

For a long line in a minified bundle, try
`tokensaver select --columns 80 -m 'throw ' dist/bundle.js`.
The [CLI and MCP excerpt options](reference.md#find-text-in-long-lines)
show every hit with nearby text and exact byte ranges. Use ordinary
`select` if you need complete lines, including any distant diagnostics.

For a repetitive log, use `tokensaver pack --keep customer=0427 < invoice.log`
or `{"op":"pack","path":"invoice.log","match":"customer=0427"}`.
Repeat `--keep` for up to eight literals or pass them in MCP `args`.
The matching rows stay visible. The rest can use reversible blocks or tables.
Use `read --match` if you only need the matching lines.

For repeated reads, `tokensaver read --since view file.go` can confirm that
a selection is unchanged without writing a cache. If your client retains
the previous text and can apply line edits, [incremental results](reference.md#recheck-changed-results)
also cover small changes, overlapping ranges and whole batches. Use ordinary
reads for one-off questions.

An explicit `cache: true` on a regular file reuses a rendered result after
checking the content. Directory listings and shell commands run fresh.
`--inspect` adds batch, brief, log, pack, select, except, symbols, locate, refs, related, json and, with caching enabled, snapshots.
`--batch-only` limits the tool to read and batch.

Shell access requires `--allow-shell` and permits commands outside the read
root with your user's permissions. Shell summaries may include a recall hint.
Without room for a usable hint a reply may exceed the requested limit. Past
10 MiB of captured output MCP reports the omission and shows excerpts.

Preview client-specific advice with `tokensaver rules --agent codex --print`.
Replace `codex` with `claude`, `kiro` or `opencode` for their guidance. [Install the
instructions](agents.md#compatibility-ladder-hook--mcp--rules-file) or
use this example in `AGENTS.md` or `CLAUDE.md`.

> Use native grep for a small search. For a broad source inventory, use
> `op: locate` with the literals in `args`. Inspect the code before making changes.
> When you need a large test log and a small source file together,
> try tokensaver `op: batch`. For Go tests use `{"path":"run.log","match":"FAIL","context":3}`
> alongside `{"path":"main.go"}` in `files`. Omit `context` on files without a match.
> Check any missing evidence before editing and run fresh tests. If one file exceeds the budget,
> retry just that file with a narrower match or line range.

## Condense a command

```sh
./build/tokensaver run go test -v ./...
./build/tokensaver recall --list
./build/tokensaver recall <id> --grep FAIL
```

A supported analyzer can request a structured report, and filters can omit
context. Use the recall ID to check a saved result. Recall redacts recognized
credentials and has size and retention limits. For the original command and
output, use `tokensaver bypass COMMAND ARGS...`.

When rechecking a long search after an edit, run
`tokensaver recheck -- rg --sort path -nF 'parseOrder' src`.
Keep the result and pass its first-line tag with `--since` next time.
The command always runs again. [CLI and MCP rechecks](commands.md#recheck-a-command)
help most with stable results. Small or changing outputs can cost more.

For [file discovery](commands.md#file-listings), use a targeted
search when you know the filename. For a broad overview, opt into
`TOKENSAVER_RUN=paths tokensaver run rg --files`. This groups adjacent
filenames by directory. Verify exact paths before editing. One reader
missed an answer from a grouped list in our [live check](../benchmarks/RESULTS.md#file-discovery).

Building a local client that needs the exact command output?
[Raw line rechecks](commands.md#recheck-unfiltered-output) let software
verify and reconstruct the result. This opt-in CLI mode bypasses filters
and returns unredacted data. On a [144-command replay](../benchmarks/RESULTS.md#exact-command-lines),
command and response tokens fell 85.52% against direct commands, including
first calls. The repeat calls alone saved 91.36%. Whole agent sessions
were outside this test.

For repeated output, try [opt-in console packing](commands.md#pack-repeated-console-rows)
by setting `TOKENSAVER_RUN=pack` for an agent’s `tokensaver run` command.
Direct terminal output stays raw. The agent can use a recall ID to inspect the original rows.
On [27 recorded commands](../benchmarks/RESULTS.md#opt-in-command-packing),
26 outputs were smaller than the originals, with **86.75% fewer output tokens** in total.
The median reduction was 90.29%. Fourteen of 27 saved at least 90%.
The default renderer saved 47.35% in total on these same commands.
Whole-session savings depend on the task and client.

For an experimental overview of repetitive reports, try
[`TOKENSAVER_RUN=templates`](commands.md#experimental-console-templates).
It saved **90.44% of output tokens** across the same 27 commands. Sixteen
saved at least 90% individually. In a [live eight-field check](../benchmarks/RESULTS.md#console-template-accuracy),
Sonnet got every field right. Luna failed the check in every mode.
Verify exact values against the stored output before acting. To keep
file paths next to matching lint rows, use
`tokensaver recall ID --header '^src/' --grep 'warning'`.

Hooks and project rules are optional. Review [how hooks, filters and analyzers work](commands.md)
and [what gets stored locally](../SECURITY.md#data-stored-on-disk) before enabling them.
The optional [provider proxy and delegation](reference.md#provider-api-proxy-and-delegation)
send requests to configured providers. Sending with `ask` requires your
agent CLI. Local previews and the MCP server need no account.
