"""Summarize recorded automatic draft and edit studies offline.

The studies have different tasks and use different prompt versions. Totals
describe the recorded sample, not a random sample or a single release.
"""

import json
from collections import defaultdict
from pathlib import Path
from statistics import median

import workflows


def pairs(rows, key, count):
    by_case = {}
    for row in rows:
        k = (row[key], row["enabled"])
        if (
            k in by_case
            or type(row["enabled"]) is not bool
            or type(row["passed"]) is not bool
            or row["total"] != row["input"] + row["output"]
            or not 0 <= row["cache_read"] <= row["input"]
            or row["input"] <= 0
            or row["output"] < 0
        ):
            raise ValueError("invalid session")
        by_case[k] = row
    if len(by_case) != 2 * count:
        raise ValueError("incomplete study")
    result = []
    for (case, enabled), a in by_case.items():
        if enabled:
            continue
        b = by_case.get((case, True))
        if (
            not b
            or not a["fixture"]
            or any(
                a.get(field) != b.get(field)
                for field in ("agent", "model", "fixture", "effort")
            )
        ):
            raise ValueError("unmatched session")
        result.append((a, b))
    if len(result) != count:
        raise ValueError("unmatched session")
    return result


def summarize(sample):
    native, draft = zip(*sample, strict=True)
    before = sum(r["total"] for r in native)
    after = sum(r["total"] for r in draft)
    return {
        "pairs": len(sample),
        "cheaper": sum(b["total"] < a["total"] for a, b in sample),
        "cheaper_and_passed": sum(
            b["total"] < a["total"] and b["passed"] for a, b in sample
        ),
        "cheaper_and_both_passed": sum(
            b["total"] < a["total"] and a["passed"] and b["passed"] for a, b in sample
        ),
        "regressions": sum(a["passed"] and not b["passed"] for a, b in sample),
        "saved_at_least_90": sum(10 * b["total"] <= a["total"] for a, b in sample),
        "tokens": [before, after],
        "saved_percent": round(100 * (1 - after / before), 2),
        "median_percent": round(
            100 * median(1 - b["total"] / a["total"] for a, b in sample), 2
        ),
        "excluding_cache_reads": [
            sum(r["total"] - r["cache_read"] for r in side) for side in (native, draft)
        ],
        "passed": [sum(r["passed"] for r in side) for side in (native, draft)],
        "tool_calls": [sum(len(r["tools"]) for r in side) for side in (native, draft)],
    }


def samples():
    def read(name):
        return json.loads(Path(__file__).with_name(name + ".json").read_text())

    groups = defaultdict(list)
    for study, sample in (
        ("workflows", pairs(workflows.recorded("final"), "task", 24)),
        ("stdlib_questions", pairs(read("stdlib_questions"), "case", 4)),
        ("diagnosis", pairs(read("diagnosis"), "case", 5)),
    ):
        groups[study] = sample
        for a, b in sample:
            groups["all"].append((a, b))
            groups[a["agent"]].append((a, b))
    # Preserve the original report keys for reproducibility. The newer
    # OpenCode rows count reasoning separately and lack a cache breakdown.
    combined = list(groups["all"])
    for study in ("related-stdlib", "lookup_sessions"):
        rows = [r for r in read(study) if r["agent"] in ("codex", "claude")]
        groups[study] = pairs(rows, "case", 2)
        combined.extend(groups[study])
    groups["expanded"] = combined
    groups["expanded_no_draft_tools"] = [(a, b) for a, b in combined if not b["tools"]]
    named = [r for r in read("named-sessions") if r["agent"] in ("codex", "claude")]
    groups["named"] = pairs(named, "case", 2)
    groups["with_named"] = combined + groups["named"]
    for study in ("multi-source", "multi-traces", "multi-pilot"):
        rows = [r for r in read(study) if r["agent"] in ("codex", "claude")]
        groups[study] = pairs(rows, "case", 2)
    groups["with_source"] = groups["with_named"] + groups["multi-source"]
    groups["including_traces"] = groups["with_source"] + groups["multi-traces"]
    groups["including_pilot"] = groups["including_traces"] + groups["multi-pilot"]
    # Add file editing as its own stratum. Keep one native control and
    # one proposal per pair. Report the repeated prompts separately.
    groups["two_file_edits"] = pairs(read("edits"), "case", 4)
    first = [row for row in read("line-pilot") if row["agent"] != "opencode"]
    groups["line_pilot"] = pairs(first, "case", 2)
    controls = [row for row in first if not row["enabled"]]
    groups["line_tiny"] = pairs(controls + read("line-tiny"), "case", 2)
    prior = groups["with_source"] + groups["two_file_edits"]
    groups["with_initial_edits"] = prior + groups["line_pilot"]
    groups["with_latest_edits"] = prior + groups["line_tiny"]
    return groups


def report():
    return {key: summarize(sample) for key, sample in samples().items()}


if __name__ == "__main__":
    print(json.dumps(report(), indent=2))
