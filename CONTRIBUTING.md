# Contributing

Thank you for looking at tokensaver. The most valuable contributions are
filters: small TOML files that turn a verbose command output into something an
agent can read without losing the line that matters.

## Original work

Learn from an idea, a documented interface or a tool’s observable behavior.
Describe the problem and the evidence an agent must keep. Then write the
implementation, regular expressions, configuration, examples and tests
yourself. This applies to small snippets and AI-assisted changes too.

- Do not copy, translate or lightly edit code, patterns, test inputs or
  filter files from other repositories. Attribution alone does not meet
  this project rule. Link to the inspiration and describe what you learned.
- Reproduce behavior with your own commands and synthetic data. Keep
  external benchmark sources in temporary directories. Commit the runner,
  measurements and source identifiers instead of external source files.
- Use reviewed Go libraries through their package APIs. Keep the module
  versions and applicable notices with the project.
- Use only free and open-source fonts. Keep the license text with any
  bundled fonts. Product icons may identify supported apps. Record their
  sources and applicable terms in the [desktop credits](desktop/NOTICE.md).
- Explain where a change came from in the pull request. If an existing
  implementation has uncertain origins, flag it for review before reuse.

Run `python3 scripts/check-origin.py` to check source text and examples
against known retired filter digests. `go test ./internal/filters` checks the
decoded rules and sample inputs. Neither check establishes authorship.
Describe your design and the origin of test data in your pull request.

## Building and testing

Use Go 1.27.5 or newer for development. Both modules target Go 1.26
and select Go 1.27.5 as their preferred toolchain.

```sh
gofmt -l .        # must print nothing
go build -o ./build/ ./cmd/tokensaver
go vet ./...
go test ./...
./build/tokensaver filters test   # runs every built-in filter's inline tests
```

Tests must never write to your real home directory; the suite sets `HOME` to a
temporary directory and disables analytics.

## Authoring a filter

A filter lives in its own `.toml` file. Built-in filters are embedded from
`internal/filters/builtin/`; personal filters go in `~/.tokensaver/filters.toml`
and project filters in `.tokensaver/filters.toml` of a repository (after
`tokensaver trust <dir>`).

```toml
[filters.mytool]
description = "Compact mytool output"      # required
match_command = "^mytool\\b"               # required, Go regexp on the command

strip_ansi = true                          # drop terminal escape codes first
strip_lines_matching = ['^Downloading']    # drop whole lines; mutually exclusive with keep_lines_matching
# keep_lines_matching = ['^error']         # ...or keep only these lines

replace = [                                # rewrite text inside lines
  { pattern = '\d{6,}', replacement = '<id>' },
]

match_output = [                           # replace the whole result with a message
  { pattern = '^\s*$', message = "mytool: nothing to report" },
]

truncate_lines_at = 120                    # cap the width of a single line
head_lines = 40                            # keep the first lines; mutually exclusive with tail_lines
# tail_lines = 50                          # ...or the last lines
max_lines = 60                             # then cap the total number of lines
on_empty = "mytool: ok"                    # message when the result is empty

[[tests.mytool]]                           # inline tests, at least one, please
name = "keeps errors, drops noise"
input = """
Downloading a
error b
"""
expected = "error b"
```

### The pipeline, in order

1. strip ANSI escapes (when `strip_ansi`)
2. `replace`
3. `match_output` — the first pattern that matches, unless its `unless`
   pattern also matches, replaces the whole result and stops everything
4. `strip_lines_matching` **or** `keep_lines_matching`
5. `truncate_lines_at`
6. `head_lines` **or** `tail_lines`
7. `max_lines` — keeps the **first** N lines of whatever is current
8. `on_empty` applies when the result is the empty string

Lines are split on `\n` and joined with `\n`. A trailing empty line counts as
a line: `keep_lines_matching` sees it like any other. Inline tests compare
with trailing newlines trimmed on both sides.

### Rules the loader enforces

- `description` and `match_command` are required; names match
  `[A-Za-z0-9][A-Za-z0-9._-]{0,63}`.
- `strip_lines_matching` and `keep_lines_matching` are mutually exclusive, as
  are `head_lines` and `tail_lines`. Line limits must not be negative.
- Unknown keys reject the whole file, so a typo cannot silently change
  behaviour. One malformed filter is dropped and reported; the rest load.

### The TOML backslash rule

To match a literal dot in a sample filename, write `"report\\.csv$"` in a
TOML **basic string**. The first backslash escapes the second. A TOML
**literal string** passes the backslash through, so `'report\.csv$'`
represents the same pattern.

### Choosing what a filter may hide

Never drop a line an agent might need to act: error messages, file paths with
line numbers, exit summaries. Prefer keeping the *tail* of build output —
failures are usually printed last — and the head of listings. Add an
`on_empty` message so silence stays distinguishable from a crash.

## Project filters and trust

A project filter file is only honoured in a directory the user has approved:

```sh
tokensaver trust .       # record the SHA-256 of .tokensaver/filters.toml
tokensaver trust --list
tokensaver trust --revoke .
```

Editing the file afterwards disables it until it is trusted again. This keeps
a cloned repository from switching on output rewriting by itself.

## Pre-commit checklist

- `gofmt -l .` prints nothing; `go build ./...`, `go vet ./...` and
  `go test ./...` are green.
- New filters ship with inline tests and pass `tokensaver filters test`.
- Documentation and `benchmarks/RESULTS.md` state measured numbers only, and
  keep negative results.

## Reporting bugs and security issues

Bug reports: open a GitHub issue with the template. Security: see
[SECURITY.md](SECURITY.md) — please use the private advisory channel.
