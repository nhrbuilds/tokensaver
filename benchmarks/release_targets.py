"""Public-release targets and where current evidence stands.

Targets come from the project plan and are never weakened here. Each one is
compared against recorded evidence and reported as met, not met, or
unverified when no qualifying recording exists. Recorded historical samples
are labelled separately from the live 288-session release gate, missing data
is unknown rather than zero, and values are compared before any display
rounding.

Run from the repository root:

    python3 -B benchmarks/release_targets.py
    python3 -B benchmarks/release_targets.py --write benchmarks/RELEASE_TARGETS.md
"""

import argparse
import json
from pathlib import Path

import replay_sources
import telemetry
import workflow_coverage
import workflows

ROOT = Path(__file__).resolve().parents[1]
BENCH = ROOT / "benchmarks"

# Exact plan targets. Comparisons use the kind below.
TARGETS = {
    "deterministic-evidence-preservation": ("Deterministic evidence preservation", "at-least", 100.0, "100%"),
    "known-unresolved-correctness-regressions": ("Known unresolved correctness regressions", "exactly", 0, "0"),
    "paired-accuracy-regressions": ("Paired accuracy regressions", "exactly", 0, "0"),
    "paired-exact-format-regressions": ("Paired exact-format regressions", "exactly", 0, "0"),
    "useful-workflow-coverage": ("Useful workflow coverage", "at-least", 90.0, "≥90%"),
    "aggregate-whole-session-savings": ("Aggregate whole-session savings", "at-least", 90.0, "≥90%"),
    "median-whole-session-savings": ("Median whole-session savings", "at-least", 90.0, "≥90%"),
    "correct-tasks-at-90": ("Correct tasks saving at least 90%", "at-least", 80.0, "≥80%"),
    "tasks-with-negative-savings": ("Tasks with negative savings", "at-most", 5.0, "≤5%"),
    "failed-mcp-calls": ("Failed MCP calls", "below", 5.0, "<5%"),
    "repeated-identical-failures": ("Repeated identical failures", "below", 1.0, "<1%"),
    "invalid-recovery-suggestions": ("Invalid recovery suggestions", "exactly", 0, "0"),
    "benchmark-provenance-validation": ("Benchmark provenance validation", "at-least", 100.0, "100%"),
    "supported-client-setup": ("Supported client setup success", "at-least", 100.0, "100% of verified configurations"),
}

PERCENT_KEYS = {
    "deterministic-evidence-preservation",
    "useful-workflow-coverage",
    "aggregate-whole-session-savings",
    "median-whole-session-savings",
    "correct-tasks-at-90",
    "tasks-with-negative-savings",
    "failed-mcp-calls",
    "repeated-identical-failures",
    "benchmark-provenance-validation",
    "supported-client-setup",
}


def compare_target(kind, threshold, value):
    if value is None:
        return "unverified"
    if kind == "at-least":
        return "met" if value >= threshold else "not met"
    if kind == "at-most":
        return "met" if value <= threshold else "not met"
    if kind == "below":
        return "met" if value < threshold else "not met"
    if kind == "exactly":
        return "met" if value == threshold else "not met"
    raise ValueError(f"unknown comparison {kind}")


def holdout_summary():
    """Count observations and distinct inputs; keep all raw records intact."""
    files = (
        "holdout.json",
        "holdout-after-b6.json",
        "holdout-fresh.json",
        "holdout-suite.json",
    )
    rows = []
    for name in files:
        rows.extend(json.loads((BENCH / name).read_text())["rows"])
    return {
        "files": len(files),
        "observations": len(rows),
        "unique_inputs": len({row.get("sha256") for row in rows}),
        "unique_input_fact_pairs": len(
            {(row.get("sha256"), row.get("facts_sha256")) for row in rows}
        ),
        "lost": sum(1 for row in rows if row["lost"]),
    }


def exhaustive_summary():
    """Count the complete checks, the only basis for the preservation target."""
    record = json.loads((BENCH / "holdout-exhaustive-after-fixes.json").read_text())
    rows = record["rows"]
    return {
        "current": record.get("source_sha256") == replay_sources.digest(),
        "raw": sum(1 for row in rows if row["path"] == "raw"),
        "cases": len(rows),
        "complete": sum(1 for row in rows if row["complete"]),
        "incomplete": [row["name"] for row in rows if not row["complete"]],
    }


def deterministic_evidence():
    checks = exhaustive_summary()
    cases = checks["cases"]
    percent = 100.0 * checks["complete"] / cases if cases else None
    stale = ""
    if not checks["current"]:
        percent = None
        stale = (
            "unverified: the recording is stale, because the reducer sources or "
            "cases changed after it was made. Old result, "
        )
    sampled = holdout_summary()
    note = (
        f"{stale}Complete checks only (holdout-exhaustive-after-fixes.json, not a release gate): "
        f"{checks['complete']} of {cases} synthetic cases preserved every record; "
        f"incomplete: {', '.join(checks['incomplete']) or 'none'}. "
        f"{checks['raw']} of them returned the raw output unchanged, so they test no reducer. "
        "Not counted here, because they are sampled checks of hand-picked facts: "
        f"{sampled['observations']} observations from historical holdouts, "
        f"{sampled['unique_inputs']} unique input hashes and "
        f"{sampled['unique_input_fact_pairs']} distinct input/fact-hash pairs across "
        f"{sampled['files']} files, {sampled['lost']} lost facts "
        "(holdout-first.json keeps the one historical lost fact that was fixed)"
    )
    return percent, note


def layer_b_summary():
    data = json.loads((BENCH / "holdout-suite.json").read_text())
    rows = data["rows"]
    totals = data["totals"]["o200k_base"]
    fresh = json.loads((BENCH / "holdout-unseen.json").read_text())
    return {
        "cases": len(rows),
        "families": len({row["family"] for row in rows}),
        "reduction": totals["reduction"],
        "lost": data["totals"]["cases_with_lost_facts"],
        "fresh_cases": len(fresh["rows"]),
        "fresh_families": len({row["family"] for row in fresh["rows"]}),
        "fresh_lost": fresh["totals"]["cases_with_lost_facts"],
    }


def regressions():
    manifest = json.loads((BENCH / "regressions" / "manifest.json").read_text())
    entries = manifest["entries"]
    deterministic_open = sum(
        1 for entry in entries if entry["deterministic"] and entry["status"] != "fixed"
    )
    open_records = sum(1 for entry in entries if entry["status"] != "fixed")
    return deterministic_open, open_records, len(entries)


def paired():
    rows = workflows.recorded("final")
    by_task = {}
    for row in rows:
        by_task[row["task"], row["enabled"]] = row
    pairs = [
        (by_task[task, False], by_task[task, True])
        for task in sorted({row["task"] for row in rows})
    ]
    accuracy = sum(a["passed"] and not b["passed"] for a, b in pairs)
    exact = sum(a["exact"] and not b["exact"] for a, b in pairs)
    return accuracy, exact


def mcp_evidence():
    """Failure-specific historical telemetry; missing fields are unknown."""
    study = json.loads((BENCH / "opencode-subq-study.json").read_text())
    rows = study["rows"]
    read = [telemetry.interpret(row) for row in rows]
    usable = bool(read) and all(
        row["mcp_calls"] is not None and row["mcp_errors"] is not None for row in read
    )
    calls = sum(row["mcp_calls"] for row in read) if usable else None
    errors = sum(row["mcp_errors"] for row in read) if usable else None
    failed = 100.0 * errors / calls if calls else None
    specific = [row for row in read if row["mcp_repeat_failures"] is not None]
    if usable and calls and len(specific) == len(rows):
        repeat_failures = sum(row["mcp_repeat_failures"] for row in specific)
        repeated = 100.0 * repeat_failures / calls
        repeated_known = True
    else:
        repeat_failures = None
        repeated = None
        repeated_known = False
    return {
        "calls": calls,
        "errors": errors,
        "failed_percent": failed,
        "repeat_failures": repeat_failures,
        "repeated_percent": repeated,
        "repeated_known": repeated_known,
        "model": study.get("model"),
        "study_note": study.get("note"),
        "reported_cost": study.get("spent"),
    }


def mcp_failed_note(data):
    if data["calls"] is None:
        return "unknown: the historical OpenCode study lacks usable MCP call telemetry"
    cost = data.get("reported_cost")
    cost_text = f"{cost:.4f}" if isinstance(cost, (int, float)) else "an unreported amount"
    return (
        "Historical OpenCode sample (not the release gate): "
        f"{data['calls']} MCP calls, {data['errors']} failed for model "
        f"{data['model']} with nonzero reported cost {cost_text}; "
        "the recorded study note says it is not the release gate"
    )


def mcp_repeated_note(data):
    if data["repeated_known"]:
        return (
            "Historical OpenCode sample (not the release gate): "
            f"{data['repeat_failures']} repeated identical failures of "
            f"{data['calls']} calls from failure-specific telemetry"
        )
    return (
        "unknown: the historical OpenCode sample records total repeated requests "
        "only, not failure-specific repeated identical failures"
    )


def measure():
    coverage = workflow_coverage.measure(workflows.recorded("final"))
    preservation, preservation_note = deterministic_evidence()
    deterministic_open, open_records, entries = regressions()
    accuracy, exact = paired()
    mcp = mcp_evidence()
    layer_b = layer_b_summary()
    observations = {
        "deterministic-evidence-preservation": (preservation, preservation_note),
        "known-unresolved-correctness-regressions": (
            open_records,
            f"{deterministic_open} deterministic records are unresolved across {entries} frozen entries; the {open_records} open records are model-dependent historical failures kept documented or evidence-incomplete",
        ),
        "paired-accuracy-regressions": (
            accuracy,
            "Historical paired sample (not the release gate): 24 tasks, 2 agents; the live 288-session release study has not been run",
        ),
        "paired-exact-format-regressions": (
            exact,
            "Historical paired sample (not the release gate): exact-format answers in the recorded workflow sample",
        ),
        "useful-workflow-coverage": (
            coverage["release_coverage_exact"],
            (
                "Historical paired sample (not the release gate): weighted correct-and-cheaper task success over the total planned weight; "
                f"unrecorded families ({', '.join(coverage['missing']) or 'none'}; {coverage['missing_weight']}% of the weight) count as not covered"
            ),
        ),
        "aggregate-whole-session-savings": (
            coverage["aggregate_savings_exact"],
            f"Historical paired sample (not the release gate); live release study not run; Layer B holdout (sampled checks of hand-picked facts) recorded a {layer_b['reduction']:.2f}% reduction with older code (SUITE.md has the rerun) across {layer_b['cases']} workloads and {layer_b['families']} families with {layer_b['lost']} lost facts, plus a separate fresh unseen holdout of {layer_b['fresh_cases']} workloads across {layer_b['fresh_families']} families with {layer_b['fresh_lost']} lost facts",
        ),
        "median-whole-session-savings": (
            coverage["median_savings_exact"],
            "Historical paired sample (not the release gate): median of per-task savings",
        ),
        "correct-tasks-at-90": (
            coverage["tasks_90_percent_exact"],
            f"Historical paired sample (not the release gate): {coverage['tasks_90']} of {coverage['tasks']} recorded paired tasks saved at least 90%",
        ),
        "tasks-with-negative-savings": (
            coverage["consuming_more_percent_exact"],
            f"Historical paired sample (not the release gate): {coverage['consuming_more']} of {coverage['tasks']} recorded paired tasks used more tokens after optimization",
        ),
        "failed-mcp-calls": (mcp["failed_percent"], mcp_failed_note(mcp)),
        "repeated-identical-failures": (
            mcp["repeated_percent"],
            mcp_repeated_note(mcp),
        ),
        "invalid-recovery-suggestions": (
            None,
            "unknown: no recorded sample of recovery suggestions; the counting and wording are pinned by internal/server/retry_test.go and internal/analytics/recovered_test.go",
        ),
        "benchmark-provenance-validation": (
            None,
            "unknown: no current modern release recording to validate; the validator accept and reject paths are covered by benchmarks/test_provenance.py",
        ),
        "supported-client-setup": (
            None,
            "unverified: no auditable configuration test artifact. Configuration parsing and installers are covered by repository tests for 7 clients (Claude Code, Codex, Gemini, Copilot, OpenCode, Kiro, Vibe); client discovery is covered by desktop agent tests; real tool invocation has no current live recording. Cursor configuration is generated only",
        ),
    }
    rows = []
    for key, (name, kind, threshold, label) in TARGETS.items():
        value, note = observations[key]
        rows.append(
            {
                "key": key,
                "name": name,
                "threshold": label,
                "observed": value,
                "status": compare_target(kind, threshold, value),
                "note": note,
            }
        )
    return rows


def format_observed(row):
    value = row["observed"]
    if value is None:
        return "unknown"
    if row["key"] in PERCENT_KEYS:
        return f"{value:.2f}%"
    return str(value)


def report():
    rows = measure()
    counts = {"met": 0, "not met": 0, "unverified": 0}
    for row in rows:
        counts[row["status"]] += 1
    lines = [
        "# Release targets",
        "",
        "Engineering targets from the project plan, compared with recorded",
        "evidence. Targets are not weakened; when a target is unreachable or no",
        "qualifying recording exists, the observed result is reported as unknown",
        "or unverified. Recorded historical samples are distinguished from the",
        "live 288-session release gate, which has not been run.",
        "",
        "| Target | Threshold | Observed | Status | Evidence and limitation |",
        "| --- | ---: | ---: | --- | --- |",
    ]
    for row in rows:
        lines.append(
            f"| {row['name']} | {row['threshold']} | {format_observed(row)} | {row['status']} | {row['note']} |"
        )
    lines += [
        "",
        f"{counts['met']} of {len(rows)} targets are met, {counts['not met']} are not met",
        f"and {counts['unverified']} are unverified by current evidence. Unverified",
        "rows are not counted as met. The live 288-session release study is the",
        "missing evidence for most session-level targets.",
        "",
    ]
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", type=Path, help="write the report to a file")
    args = parser.parse_args()
    text = report()
    if args.write:
        args.write.write_text(text)
    else:
        print(text, end="")


if __name__ == "__main__":
    main()
