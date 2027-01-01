# Workflow coverage

Definitions and a recorded measurement of the plan's workflow coverage.
This sample is synthetic and describes only these tasks; it does not
estimate the share of all developer work.

## Definitions

Release coverage = each recorded family's task success rate times its
workflow weight, summed and divided by the total planned weight, times
100. Unrecorded weight counts as not covered. This figure feeds the
useful workflow coverage release target; here it is historical evidence.
Release-qualified coverage is the same figure from a recording that
qualifies for release, and is unknown until one exists.

Correctness-preserving savings = whole-session savings where each
unsuccessful pair is charged the larger of its native and enabled totals.

Weighted family-presence coverage = weight of workflow families with
at least one successful task, divided by total workflow weight, times
100. A task is a successful optimization when the enabled answer passed
the grader, kept the requested output format, was prepared by
TokenSaver, and used fewer total session tokens than the native arm.
This family-presence figure is descriptive: it is not a task success
rate and does not feed the release target. Weights come from the plan's
table and are not tuned to the sample.

Tracked separately and never folded into useful coverage: technical
support (the COVERAGE.md command table), actual agent adoption (tasks
prepared and tasks that made a tool call), correct completion rate,
and routing recommendations. A routing recommendation is not a saving;
this sample records no routing-only recommendation, so none is counted.

## Recorded workflows (final)

| Metric | Value |
| --- | ---: |
| Paired tasks | 24 |
| Successful optimizations | 18 |
| Release coverage (historical; weighted success over total planned weight) | 59.5% |
| Release-qualified coverage | unknown (no qualifying recording) |
| Task success rate | 75.0% |
| Weighted family-presence coverage (at least one successful task per family) | 82.0% |
| Weighted task success rate (recorded families) | 72.56% |
| Unweighted family coverage | 76.92% |
| Total planned weight | 100 |
| Worked weight | 82 / 100 |
| Recorded family weight | 82 / 100 |
| Unrecorded family weight | 18 / 100 |
| Correct completion (enabled) | 95.83% |
| Correct completion (native) | 87.5% |
| Accuracy regressions | 0 |
| Tasks prepared by TokenSaver | 100.0% |
| Tasks with a tool call | 25.0% |
| Aggregate whole-session savings | 61.72% |
| Correctness-preserving savings | 55.88% |
| Uncached whole-session savings | 62.85% |
| Median per-task savings | 53.85% |
| Accuracy regression rate | 0.0% |
| Formatting regression rate | 0.0% |
| Tasks saving at least 90% | 0.0% |
| Negative-saving frequency | 8.33% |
| Failed MCP calls (historical sample, separate denominator) | 42.08% |
| Observed follow-up success after a failure (historical sample) | unknown (historical sample lacks follow-up telemetry) |
| Answer-output-only theoretical upper bound | 99.87% |

Denominators are kept separate: session savings use paired native and
enabled totals; the median uses each task's own percentage; the 90% and
negative frequencies use paired tasks; regression rates use correct or
exact-format baseline answers; failed MCP calls and follow-up successes come
from a separate historical MCP sample. A follow-up success does not prove
recovery. Output compression from the verbose-output
benchmark is not whole-session savings and is not mixed into these rows.

The answer-output-only theoretical upper bound removes only the enabled
answers' output tokens (1341) from the native total. It is not an
achievable forecast, and it says nothing about the size of any component
that is not recorded.

## Token components

A component is measured only if every row records it. Components can
overlap, so they are not summed.

| Component | Status | Native tokens | Enabled tokens |
| --- | --- | ---: | ---: |
| system instructions | not recorded | - | - |
| agent instructions | not recorded | - | - |
| tool schemas | not recorded | - | - |
| user prompts | not recorded | - | - |
| tool arguments | not recorded | - | - |
| tool responses | not recorded | - | - |
| repeated context | not recorded | - | - |
| output | measured | 3544 | 1341 |
| reasoning | not recorded | - | - |
| cache reads | measured | 805446 | 310564 |
| cache writes | not recorded | - | - |
| requests | not recorded | - | - |
| failed attempts | not recorded | - | - |

## Workflow families

| Workflow family | Weight | Tasks | Successful | Success rate | Status |
| --- | ---: | ---: | ---: | ---: | --- |
| source-understanding | 15% | 2 | 2 | 100.00% | covered |
| code-navigation | 10% | 2 | 1 | 50.00% | covered |
| bug-diagnosis | 12% | 0 | 0 | unknown | not recorded |
| feature-implementation | 12% | 2 | 1 | 50.00% | covered |
| refactoring | 10% | 2 | 1 | 50.00% | covered |
| build-failures | 8% | 4 | 4 | 100.00% | covered |
| testing | 8% | 4 | 2 | 50.00% | covered |
| git-review | 7% | 2 | 2 | 100.00% | covered |
| configuration | 5% | 2 | 2 | 100.00% | covered |
| logs | 5% | 2 | 1 | 50.00% | covered |
| multi-file-change | 4% | 0 | 0 | unknown | not recorded |
| documentation | 2% | 2 | 2 | 100.00% | covered |
| infrastructure | 2% | 0 | 0 | unknown | not recorded |

The weighted task success rate weights each recorded family's task success
rate by its workflow weight over the recorded family weight; unrecorded
families are excluded rather than counted as failures.

Observed failures: none.
Not recorded: bug-diagnosis, multi-file-change, infrastructure.

## Technical support coverage

53 of 60 command mappings in COVERAGE.md have a
dedicated or generic path (88.33%); the rest are passthrough.
Counts: 44 analyzer, 6 filter,
3 generic, 7 passthrough.
Technical support does not establish useful workflow coverage.
