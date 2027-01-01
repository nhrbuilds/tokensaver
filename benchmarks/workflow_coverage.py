"""Useful workflow coverage from recorded paired workflows.

A successful optimization is a task whose enabled answer passed the grader,
kept the requested output format, was prepared by TokenSaver, and used fewer
total session tokens than the native arm. Release coverage is the weighted
task success rate over the total planned weight, so unrecorded weight earns
nothing; family presence is descriptive only. Coverage weights come from the
plan's workflow table and are not tuned to the recorded sample. Technical
support, agent adoption, completion and routing are reported separately and
never folded into useful coverage. A routing recommendation is not a saving.

Run from the repository root:

    python3 -B benchmarks/workflow_coverage.py
    python3 -B benchmarks/workflow_coverage.py --write benchmarks/WORKFLOW_COVERAGE.md
"""

import argparse
import json
import re
from pathlib import Path

import savings
import telemetry
import workflows

ROOT = Path(__file__).resolve().parents[1]

# Initial workflow distribution from the plan. Weights sum to 100.
WORKFLOW_WEIGHTS = {
    "source-understanding": 15,
    "code-navigation": 10,
    "bug-diagnosis": 12,
    "feature-implementation": 12,
    "refactoring": 10,
    "build-failures": 8,
    "testing": 8,
    "git-review": 7,
    "configuration": 5,
    "logs": 5,
    "multi-file-change": 4,
    "documentation": 2,
    "infrastructure": 2,
}

# Recorded task family in sessions.FAMILIES -> plan workflow family.
TASK_FAMILY = {
    "small-file": "source-understanding",
    "navigation": "code-navigation",
    "test-fix": "testing",
    "build": "build-failures",
    "logs": "logs",
    "diff": "git-review",
    "refactor": "refactoring",
    "configuration": "configuration",
    "docs": "documentation",
    "implementation": "feature-implementation",
}


def pairs(rows):
    """Group the completed paired rows by task and require both arms."""
    by_task = {}
    for row in rows:
        key = (row["task"], row["enabled"])
        if key in by_task:
            raise ValueError("duplicate arm for task")
        by_task[key] = row
    tasks = sorted({task for task, _ in by_task})
    if len(tasks) * 2 != len(by_task):
        raise ValueError("incomplete schedule")
    out = []
    for task in tasks:
        a, b = by_task[task, False], by_task[task, True]
        if a["family"] != b["family"] or a["fixture"] != b["fixture"]:
            raise ValueError(f"arms differ for task {task}")
        out.append((a, b))
    return out


def successful(native, enabled):
    """The plan's definition of a successful optimization for one task."""
    return (
        enabled["passed"]
        and enabled["exact"]
        and enabled["prepared"]
        and enabled["total"] < native["total"]
    )


def uncached_total(row):
    """Whole-session tokens excluding cached input reads.

    Workflow rows record total = input + output with cache_read inside input,
    so removing cached reads keeps uncached input, output and reasoning-in-
    output exactly once.
    """
    return row["total"] - (row.get("cache_read") or 0)


def mcp_historical():
    study = json.loads((ROOT / "benchmarks" / "opencode-subq-study.json").read_text())
    rows = study["rows"]
    read = [telemetry.interpret(row) for row in rows]

    def known_sum(key):
        values = [row[key] for row in read]
        return None if not values or None in values else sum(values)

    calls, errors = known_sum("mcp_calls"), known_sum("mcp_errors")
    failed = 100.0 * errors / calls if calls and errors is not None else None
    recovered = known_sum("mcp_followup_successes")
    rate = 100.0 * recovered / errors if errors and recovered is not None else None
    return {"calls": calls, "errors": errors, "failed_percent": failed, "recovered": recovered, "recovery_rate": rate}


# Token components and the row field that records each one, if any does.
COMPONENTS = (
    ("system instructions", None),
    ("agent instructions", None),
    ("tool schemas", None),
    ("user prompts", None),
    ("tool arguments", None),
    ("tool responses", None),
    ("repeated context", None),
    ("output", "output"),
    ("reasoning", "reasoning"),
    ("cache reads", "cache_read"),
    ("cache writes", "cache_write"),
    ("requests", None),
    ("failed attempts", None),
)


def components(paired):
    """Native and enabled token totals per component.

    A component is measured only if every row records it. Otherwise both
    totals are None; nothing is estimated from the rows that do.
    """
    arms = list(zip(*paired))
    out = {}
    for name, field in COMPONENTS:
        measured = field is not None and all(
            type(row.get(field)) is int for arm in arms for row in arm
        )
        out[name] = tuple(sum(row[field] for row in arm) for arm in arms) if measured else None
    return out


def measure(rows):
    paired = pairs(rows)
    coverage = {family: {"tasks": 0, "success": 0} for family in WORKFLOW_WEIGHTS}
    unknown = set()
    for native, enabled in paired:
        family = TASK_FAMILY.get(native["family"])
        if family is None:
            unknown.add(native["family"])
            continue
        ok = successful(native, enabled)
        coverage[family]["tasks"] += 1
        coverage[family]["success"] += ok
    if unknown:
        raise ValueError(f"unmapped task families: {sorted(unknown)}")
    covered = [f for f in WORKFLOW_WEIGHTS if coverage[f]["success"] > 0]
    observed_failures = [
        f
        for f in WORKFLOW_WEIGHTS
        if coverage[f]["tasks"] > 0 and coverage[f]["success"] == 0
    ]
    missing = [f for f in WORKFLOW_WEIGHTS if coverage[f]["tasks"] == 0]
    total_weight = sum(WORKFLOW_WEIGHTS.values())
    useful_weight = sum(WORKFLOW_WEIGHTS[f] for f in covered)
    recorded_weight = sum(
        WORKFLOW_WEIGHTS[f] for f in WORKFLOW_WEIGHTS if coverage[f]["tasks"] > 0
    )
    missing_weight = total_weight - recorded_weight
    weighted_successes = sum(
        WORKFLOW_WEIGHTS[f] * coverage[f]["success"] / coverage[f]["tasks"]
        for f in WORKFLOW_WEIGHTS
        if coverage[f]["tasks"] > 0
    )
    release_exact = 100 * weighted_successes / total_weight
    pairs_n = len(paired)
    cheaper = sum(b["total"] < a["total"] for a, b in paired)
    more = sum(b["total"] > a["total"] for a, b in paired)
    at_90 = sum(
        successful(a, b) and 10 * b["total"] <= a["total"] for a, b in paired
    )
    prepared = sum(b["prepared"] for _, b in paired)
    called = sum(bool(b["tools"]) for _, b in paired)
    native_total = sum(a["total"] for a, b in paired)
    auto_total = sum(b["total"] for a, b in paired)
    native_uncached = sum(uncached_total(a) for a, b in paired)
    auto_uncached = sum(uncached_total(b) for a, b in paired)
    # An unsuccessful pair earns no saving: it is charged the dearer arm.
    preserving_total = sum(
        b["total"] if successful(a, b) else max(a["total"], b["total"])
        for a, b in paired
    )
    preserving_exact = savings.aggregate(native_total, preserving_total)
    format_regressions = sum(a["exact"] and not b["exact"] for a, b in paired)
    format_regression_exact = savings.accuracy_regression_rate(
        format_regressions, sum(a["exact"] for a, b in paired)
    )
    mcp = mcp_historical()
    answers = sum(b["output"] for a, b in paired)
    tasks_successful = sum(successful(a, b) for a, b in paired)
    weighted_exact = 100 * useful_weight / total_weight
    unweighted_exact = 100 * len(covered) / len(WORKFLOW_WEIGHTS)
    task_exact = 100 * tasks_successful / pairs_n
    aggregate_exact = savings.aggregate(native_total, auto_total)
    median_exact = savings.median_savings([(a["total"], b["total"]) for a, b in paired])
    regressions_count = sum(a["passed"] and not b["passed"] for a, b in paired)
    regression_exact = savings.accuracy_regression_rate(
        regressions_count, sum(a["passed"] for a, b in paired)
    )
    ceiling_exact = savings.theoretical_ceiling(native_total, answers)
    consuming_exact = savings.negative_saving_frequency(more, pairs_n)
    tasks_90_exact = savings.high_saving_frequency(at_90, pairs_n)
    return {
        "tasks_successful": tasks_successful,
        "components": components(paired),
        "release_coverage_exact": release_exact,
        "release_coverage": round(release_exact, 2),
        # No recording qualifies for release yet, so this stays unknown.
        "release_qualified_coverage": None,
        "correctness_preserving_savings_exact": preserving_exact,
        "correctness_preserving_savings": round(preserving_exact, 2),
        "weighted_coverage_exact": weighted_exact,
        "unweighted_coverage_exact": unweighted_exact,
        "task_coverage_exact": task_exact,
        "aggregate_savings_exact": aggregate_exact,
        "uncached_savings_exact": savings.aggregate(native_uncached, auto_uncached),
        "format_regressions": format_regressions,
        "format_regression_rate_exact": format_regression_exact,
        "mcp_recovery_rate": mcp["recovery_rate"],
        "median_savings_exact": median_exact,
        "accuracy_regression_rate_exact": regression_exact,
        "ceiling_answers_exact": ceiling_exact,
        "consuming_more_percent_exact": consuming_exact,
        "tasks_90_percent_exact": tasks_90_exact,
        "tasks": pairs_n,
        "families_total": len(WORKFLOW_WEIGHTS),
        "families_recorded": sum(1 for f in WORKFLOW_WEIGHTS if coverage[f]["tasks"] > 0),
        "families_covered": len(covered),
        "covered": covered,
        "missing": missing,
        "observed_failures": observed_failures,
        "missing_weight": missing_weight,
        "recorded_weight": recorded_weight,
        "weighted_task_success_rate_exact": (
            100 * weighted_successes / recorded_weight if recorded_weight else None
        ),
        "weights": coverage,
        "weighted_coverage": round(100 * useful_weight / total_weight, 2),
        "weighted_task_success_rate": round(
            100 * weighted_successes / recorded_weight, 2
        )
        if recorded_weight
        else None,
        "useful_weight": useful_weight,
        "total_weight": total_weight,
        "unweighted_coverage": round(100 * len(covered) / len(WORKFLOW_WEIGHTS), 2),
        "task_coverage": round(100 * sum(successful(a, b) for a, b in paired) / pairs_n, 2),
        "correct_enabled": sum(b["passed"] for _, b in paired),
        "correct_native": sum(a["passed"] for a, b in paired),
        "completion_rate": round(100 * sum(b["passed"] for _, b in paired) / pairs_n, 2),
        "completion_native": round(100 * sum(a["passed"] for a, b in paired) / pairs_n, 2),
        "aggregate_savings": round(savings.aggregate(native_total, auto_total), 2),
        "uncached_savings": round(savings.aggregate(native_uncached, auto_uncached), 2),
        "format_regression_rate": round(format_regression_exact, 2),
        "mcp_failed_percent": round(mcp["failed_percent"], 2) if mcp["failed_percent"] is not None else None,
        "median_savings": round(
            savings.median_savings([(a["total"], b["total"]) for a, b in paired]), 2
        ),
        "accuracy_regression_rate": round(
            savings.accuracy_regression_rate(sum(a["passed"] and not b["passed"] for a, b in paired), sum(a["passed"] for a, b in paired)),
            2,
        ),
        "ceiling_answers": round(savings.theoretical_ceiling(native_total, answers), 2),
        "answer_tokens": answers,
        "native_total": native_total,
        "auto_total": auto_total,
        "regressions": sum(a["passed"] and not b["passed"] for a, b in paired),
        "prepared": prepared,
        "adoption_prepared": round(100 * prepared / pairs_n, 2),
        "called_tools": called,
        "adoption_called": round(100 * called / pairs_n, 2),
        "cheaper": cheaper,
        "consuming_more": more,
        "consuming_more_percent": round(
            savings.negative_saving_frequency(more, pairs_n), 2
        ),
        "tasks_90": at_90,
        "tasks_90_percent": round(savings.high_saving_frequency(at_90, pairs_n), 2),
    }


def support():
    """Command-level technical support from the generated COVERAGE.md table."""
    text = (ROOT / "benchmarks" / "COVERAGE.md").read_text()
    counts = {"analyzer": 0, "filter": 0, "generic": 0, "passthrough": 0}
    for line in text.splitlines():
        match = re.match(r"\|\s*[^|]+\|\s*\`[^|]+\`\s*\|\s*(\w+)\s*\|", line)
        if match and match.group(1) in counts:
            counts[match.group(1)] += 1
    total = sum(counts.values())
    supported = total - counts["passthrough"]
    return {
        "counts": counts,
        "total": total,
        "supported": supported,
        "percent": round(100 * supported / total, 2) if total else 0.0,
    }


def report(stage="final"):
    rows = workflows.recorded(stage)
    data = measure(rows)
    sup = support()
    failed_mcp_text = (
        "unknown" if data["mcp_failed_percent"] is None else f"{data['mcp_failed_percent']:g}%"
    )
    recovery_text = (
        "unknown (historical sample lacks follow-up telemetry)"
        if data.get("mcp_recovery_rate") is None
        else f"{data['mcp_recovery_rate']:.2f}%"
    )
    lines = [
        "# Workflow coverage",
        "",
        "Definitions and a recorded measurement of the plan's workflow coverage.",
        "This sample is synthetic and describes only these tasks; it does not",
        "estimate the share of all developer work.",
        "",
        "## Definitions",
        "",
        "Release coverage = each recorded family's task success rate times its",
        "workflow weight, summed and divided by the total planned weight, times",
        "100. Unrecorded weight counts as not covered. This figure feeds the",
        "useful workflow coverage release target; here it is historical evidence.",
        "Release-qualified coverage is the same figure from a recording that",
        "qualifies for release, and is unknown until one exists.",
        "",
        "Correctness-preserving savings = whole-session savings where each",
        "unsuccessful pair is charged the larger of its native and enabled totals.",
        "",
        "Weighted family-presence coverage = weight of workflow families with",
        "at least one successful task, divided by total workflow weight, times",
        "100. A task is a successful optimization when the enabled answer passed",
        "the grader, kept the requested output format, was prepared by",
        "TokenSaver, and used fewer total session tokens than the native arm.",
        "This family-presence figure is descriptive: it is not a task success",
        "rate and does not feed the release target. Weights come from the plan's",
        "table and are not tuned to the sample.",
        "",
        "Tracked separately and never folded into useful coverage: technical",
        "support (the COVERAGE.md command table), actual agent adoption (tasks",
        "prepared and tasks that made a tool call), correct completion rate,",
        "and routing recommendations. A routing recommendation is not a saving;",
        "this sample records no routing-only recommendation, so none is counted.",
        "",
        "## Recorded workflows (" + stage + ")",
        "",
        "| Metric | Value |",
        "| --- | ---: |",
        f"| Paired tasks | {data['tasks']} |",
        f"| Successful optimizations | {data['tasks_successful']} |",
        f"| Release coverage (historical; weighted success over total planned weight) | {data['release_coverage']}% |",
        "| Release-qualified coverage | unknown (no qualifying recording) |",
        f"| Task success rate | {data['task_coverage']}% |",
        f"| Weighted family-presence coverage (at least one successful task per family) | {data['weighted_coverage']}% |",
        f"| Weighted task success rate (recorded families) | {data['weighted_task_success_rate']}% |",
        f"| Unweighted family coverage | {data['unweighted_coverage']}% |",
        f"| Total planned weight | {data['total_weight']} |",
        f"| Worked weight | {data['useful_weight']} / {data['total_weight']} |",
        f"| Recorded family weight | {data['recorded_weight']} / {data['total_weight']} |",
        f"| Unrecorded family weight | {data['missing_weight']} / {data['total_weight']} |",
        f"| Correct completion (enabled) | {data['completion_rate']}% |",
        f"| Correct completion (native) | {data['completion_native']}% |",
        f"| Accuracy regressions | {data['regressions']} |",
        f"| Tasks prepared by TokenSaver | {data['adoption_prepared']}% |",
        f"| Tasks with a tool call | {data['adoption_called']}% |",
        f"| Aggregate whole-session savings | {data['aggregate_savings']}% |",
        f"| Correctness-preserving savings | {data['correctness_preserving_savings']}% |",
        f"| Uncached whole-session savings | {data['uncached_savings']}% |",
        f"| Median per-task savings | {data['median_savings']}% |",
        f"| Accuracy regression rate | {data['accuracy_regression_rate']}% |",
        f"| Formatting regression rate | {data['format_regression_rate']}% |",
        f"| Tasks saving at least 90% | {data['tasks_90_percent']}% |",
        f"| Negative-saving frequency | {data['consuming_more_percent']}% |",
        f"| Failed MCP calls (historical sample, separate denominator) | {failed_mcp_text} |",
        f"| Observed follow-up success after a failure (historical sample) | {recovery_text} |",
        f"| Answer-output-only theoretical upper bound | {data['ceiling_answers']}% |",
        "",
        "Denominators are kept separate: session savings use paired native and",
        "enabled totals; the median uses each task's own percentage; the 90% and",
        "negative frequencies use paired tasks; regression rates use correct or",
        "exact-format baseline answers; failed MCP calls and follow-up successes come",
        "from a separate historical MCP sample. A follow-up success does not prove",
        "recovery. Output compression from the verbose-output",
        "benchmark is not whole-session savings and is not mixed into these rows.",
        "",
        "The answer-output-only theoretical upper bound removes only the enabled",
        "answers' output tokens (" + str(data["answer_tokens"]) + ") from the native total. It is not an",
        "achievable forecast, and it says nothing about the size of any component",
        "that is not recorded.",
        "",
        "## Token components",
        "",
        "A component is measured only if every row records it. Components can",
        "overlap, so they are not summed.",
        "",
        "| Component | Status | Native tokens | Enabled tokens |",
        "| --- | --- | ---: | ---: |",
        *(
            f"| {name} | not recorded | - | - |"
            if totals is None
            else f"| {name} | measured | {totals[0]} | {totals[1]} |"
            for name, totals in data["components"].items()
        ),
        "",
        "## Workflow families",
        "",
        "| Workflow family | Weight | Tasks | Successful | Success rate | Status |",
        "| --- | ---: | ---: | ---: | ---: | --- |",
    ]
    for family, weight in WORKFLOW_WEIGHTS.items():
        row = data["weights"][family]
        if not row["tasks"]:
            status, rate = "not recorded", "unknown"
        elif row["success"]:
            status = "covered"
            rate = f"{100 * row['success'] / row['tasks']:.2f}%"
        else:
            status = "observed failure"
            rate = "0.00%"
        lines.append(
            f"| {family} | {weight}% | {row['tasks']} | {row['success']} | {rate} | {status} |"
        )
    lines += [
        "",
        "The weighted task success rate weights each recorded family's task success",
        "rate by its workflow weight over the recorded family weight; unrecorded",
        "families are excluded rather than counted as failures.",
        "",
        f"Observed failures: {', '.join(data['observed_failures']) or 'none'}.",
        f"Not recorded: {', '.join(data['missing']) or 'none'}.",
        "",
        "## Technical support coverage",
        "",
        f"{sup['supported']} of {sup['total']} command mappings in COVERAGE.md have a",
        f"dedicated or generic path ({sup['percent']}%); the rest are passthrough.",
        f"Counts: {sup['counts']['analyzer']} analyzer, {sup['counts']['filter']} filter,",
        f"{sup['counts']['generic']} generic, {sup['counts']['passthrough']} passthrough.",
        "Technical support does not establish useful workflow coverage.",
        "",
    ]
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--stage", choices=("final", "revision", "pilot"), default="final")
    parser.add_argument("--write", type=Path, help="write the report to a file")
    args = parser.parse_args()
    text = report(args.stage)
    if args.write:
        args.write.write_text(text)
    else:
        print(text, end="")


if __name__ == "__main__":
    main()
