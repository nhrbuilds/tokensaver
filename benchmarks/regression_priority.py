"""Prioritize the open historical regression records.

The frozen manifest and its original graders are never modified. Open records
(status other than fixed) are ordered by: missing evidence (status
evidence-incomplete), wrong reasoning (model-reasoning), ambiguous questions,
formatting, then other causes. Within a tier, deterministic reproductions and
the largest retry causes (mcp-recovery/recovery-failure/tool-misuse) come first.

Run from the repository root:

    python3 -B benchmarks/regression_priority.py
    python3 -B benchmarks/regression_priority.py --write benchmarks/regressions/PRIORITY.md
"""

import argparse
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "benchmarks" / "regressions" / "manifest.json"
REPORT = ROOT / "benchmarks" / "regressions" / "PRIORITY.md"


def tier(entry):
    if entry["status"] == "evidence-incomplete":
        return (0, "missing evidence")
    if entry["failure_type"] == "model-reasoning":
        return (1, "wrong reasoning")
    if entry["failure_type"] == "ambiguous-question":
        return (2, "ambiguous questions")
    if entry["failure_type"] == "formatting":
        return (3, "formatting")
    return (4, "other open causes")


def retry_related(entry):
    return entry["failure_type"] in {"recovery-failure", "tool-misuse"} or entry[
        "plan_category"
    ] == "mcp-recovery"


def prioritized(entries=None):
    if entries is None:
        manifest = json.loads(MANIFEST.read_text())
        entries = manifest["entries"]
    open_records = [entry for entry in entries if entry["status"] != "fixed"]
    return sorted(
        open_records,
        key=lambda entry: (
            tier(entry)[0],
            not entry["deterministic"],
            not retry_related(entry),
            entry["id"],
        ),
    )


def report():
    rows = prioritized()
    lines = [
        "# Open regression priority",
        "",
        "The 30 open historical records from the frozen regression manifest,",
        "ordered by missing evidence, wrong reasoning, ambiguous questions,",
        "formatting and other causes. Within a tier, deterministic",
        "reproductions and retry-related records come first. The manifest and",
        "its original graders stay unchanged; this report is read-only over",
        "them.",
        "",
        "| Priority | Id | Tier | Failure type | Plan category | Status | Retry |",
        "| ---: | --- | --- | --- | --- | --- | --- |",
    ]
    for index, entry in enumerate(rows, start=1):
        _, label = tier(entry)
        lines.append(
            f"| {index} | {entry['id']} | {label} | {entry['failure_type']} | "
            f"{entry['plan_category']} | {entry['status']} | "
            f"{'yes' if retry_related(entry) else 'no'} |"
        )
    lines += ["", f"Total open records: {len(rows)}.", ""]
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", type=Path, help="write the priority report")
    args = parser.parse_args()
    text = report()
    if args.write:
        args.write.write_text(text)
    else:
        print(text, end="")


if __name__ == "__main__":
    main()
