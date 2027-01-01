# Regression corpus

Permanent accuracy regression fixtures for TokenSaver benchmark failures
(project plan items 7.1 and 7.2). Every entry freezes one known failed or
degraded comparison from the recorded studies so it can be replayed without
network access or model calls.

## Layout

- ../manifest.json: version 1 schema, failure taxonomy and all entries.
- navigation, configuration, runtime, diagnostics, edits, multi-file, formatting:
  one directory per entry named by its id.
- Each entry directory holds question.txt, expected.txt and the frozen task
  fixture files. format.txt is present whenever exact_format is set;
  ambiguous questions also carry question-v2.txt and expected-v2.txt.
- A Go fixture sits under a testdata/ directory inside its entry, which the
  go tool ignores, so "go build ./..." never treats it as a package.

## Fixtures are frozen snapshots

Fixtures are original synthetic files written for this corpus. Some are
compact versions of the task generators' larger outputs (for example a log
or source tree keeps the decisive records and the same shape, with the
question and expected answer unchanged); others are reproduced in full.
Each entry names the Python function that generated the original task in
fixture.generator and the grader in grader.reference. Nothing here is
regenerated at test time, and fixtures contain no third-party code.

## Failure types

| Type | Meaning |
| --- | --- |
| missing-evidence | Required evidence was not retrieved or not present in the prepared view |
| incorrect-selection | Wrong evidence or a misleading representation was selected |
| ambiguous-question | The wording admits more than one reasonable answer |
| model-reasoning | The model misread, miscounted or mis-traced available evidence |
| formatting | The value was right or checkable but the answer shape violated the requirement |
| tool-misuse | Invalid or omitted tool arguments, or a tool not called |
| recovery-failure | Repeated failed calls or refusals, or recovery after avoidable errors |
| stale-result | An old or cached result was used |
| budget-exhaustion | A call or file budget ended the attempt early |
| client-overhead | Client setup or transport cost dominated the comparison |

## Status

- fixed: a TokenSaver software behaviour that a current Go test enforces;
  check names the test as path::TestName.
- documented: a model-dependent failure that remains open; the recording
  stores the answer text.
- evidence-incomplete: the recording has no answer text or the cause field
  is absent; evidence.note says what is missing.

Failure classification never rewrites history. The original question,
expected answer, grader and historical arm scores stay unchanged.

## Ambiguous questions and versioning

When recorded evidence shows that the original wording was ambiguous, the
entry keeps the historical question and expected answer at the top level and
sets failure_type to ambiguous-question. It adds a versioned object with:

- original: unchanged wording, expected answer and grader;
- corrected: version 2, clearer wording, expected answer and the separate
  question-v2.txt / expected-v2.txt files.

The original grade is never turned into a success retroactively. The
corrected fixture is separate and may be run independently.

## Prioritization

`benchmarks/regression_priority.py` orders the open historical records by
missing evidence, wrong reasoning, ambiguous questions, formatting and other
causes, with deterministic and retry-related records first inside each tier.
[PRIORITY.md](PRIORITY.md) is its generated report and leaves the manifest and
its original graders unchanged.

## Adding an entry

1. Verify the row and values in benchmarks/RESULTS.md and the JSON recording.
2. Create navigation|configuration|runtime|diagnostics|edits|multi-file|formatting/<id>/
   and write question.txt, expected.txt, format.txt when needed, and the
   fixture files. Add question-v2.txt and expected-v2.txt for ambiguous cases.
3. Append one manifest entry with id, category, plan_category, title,
   question, expected, exact_format, grader, fixture, historical,
   failure_type, deterministic, cause, status, check and evidence.
   historical.source points at the JSON row used (or RESULTS.md when no JSON
   exists); historical.native and historical.prepared record passed and
   tokens (null when the recording stores credits or no usage).
4. Run the validator described below.

deterministic is true only when the cause is TokenSaver software behaviour
(selection, truncation, recovery, exhaustive enumeration). A deterministic
entry needs a named check or a software_gap note in evidence.note.

## Validator

Run from the repository root:

    python3 -B -m unittest discover -s benchmarks -p 'test_regressions.py' -v

The unittest suite has no network or model calls. It checks the manifest
schema and exact taxonomy, unique kebab-case ids, category directories,
fixture file existence and UTF-8 text, presence of all ten plan categories,
resolution of every check to a func TestName( in a Go test file, status and
determinism honesty, versioned ambiguous entries, and consistency of
historical arm scores with the recorded benchmarks/*.json rows.

Full suite:

    python3 -B -m unittest discover -s benchmarks -p 'test_*.py'
