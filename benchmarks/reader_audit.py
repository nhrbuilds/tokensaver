"""Compare recorded single read-only tasks with smaller native client setups.

No model calls. Keep each task's original reader attempt, including failures.
The calibration group follows the published standalone comparison.
"""

import json
from pathlib import Path

import session_summary
import standalone

CLIENTS = ("codex", "claude")


def read(name):
    return json.loads(Path(__file__).with_name(name + ".json").read_text())


def direct(rows, count):
    normalized = []
    for row in rows:
        key = (row["agent"], row.get("case"))
        if key[0] not in CLIENTS:
            raise ValueError("unexpected reader")
        normalized.append(
            dict(row, key=key, enabled=row["prepared"], tools=row.get("tools", []))
        )
    return session_summary.pairs(normalized, "key", count)


def modes(rows, reader, count):
    # The historical runners stored client names and source hashes rather
    # than explicit model IDs. Both arms used standalone's low-effort profile.
    normalized = []
    for row in rows:
        if row["client"] in CLIENTS and row["mode"] in ("native", reader):
            normalized.append(
                dict(
                    row,
                    agent=row["client"],
                    case=row.get("file"),
                    prepared=row["mode"] == reader,
                    fixture=row.get("sha256", row.get("fixture")),
                )
            )
    return direct(normalized, count)


def samples():
    native = standalone.native_recorded()
    prepared = standalone.recorded()["revised"]
    standalone.comparison(native, prepared)
    targets = {f"workflows/{r['task']}" for r in native}
    calibration = session_summary.pairs(
        native + [r for r in prepared if r["id"] in targets], "task", 10
    )
    callers = read("caller-sessions")
    if len(callers) != 9 or callers[-1]["case"] != 2 or not callers[-1]["prepared"]:
        raise ValueError("unexpected caller repeat")
    return {
        "calibration": calibration,
        "callers": direct(callers[:-1], 4),
        "paired": direct(read("paired-sessions"), 2),
        "cycles": direct(read("cycle-sessions")["initial"], 4),
        "diff": direct(read("diff-sessions"), 2),
        "settings": direct(read("settings-sessions"), 2),
        "packed": modes(read("pack-sessions"), "pack", 4),
        "selection": modes(read("selection-sessions"), "reader", 4),
        "records": modes(read("record-sessions")["original"], "reader", 2),
        "inventory": modes(read("locate-sessions"), "reader", 2),
    }


def score(pairs):
    if not pairs:
        raise ValueError("empty audit")
    summary = session_summary.summarize(pairs)
    before, after = summary["excluding_cache_reads"]
    summary["saved_percent_excluding_cache_reads"] = round(
        100 * (1 - after / before), 2
    )
    summary["passed_and_saved_90"] = sum(
        b["passed"] and b["total"] * 10 <= a["total"] for a, b in pairs
    )
    summary["passed_and_smaller_excluding_cache_reads"] = sum(
        b["passed"] and b["total"] - b["cache_read"] < a["total"] - a["cache_read"]
        for a, b in pairs
    )
    summary["at_least_90_excluding_cache_reads"] = sum(
        10 * (b["total"] - b["cache_read"]) <= a["total"] - a["cache_read"]
        for a, b in pairs
    )
    # Hypothetical only. Many wrong answers are not detectable locally.
    retry = sum(a["total"] for a, b in pairs if not b["passed"])
    start, end = summary["tokens"]
    summary["if_failed_answers_retried"] = end + retry
    summary["saved_percent_if_retried"] = round(100 * (1 - (end + retry) / start), 2)
    return summary


def report():
    groups = samples()
    all_pairs = [pair for group in groups.values() for pair in group]
    return {
        "all": score(all_pairs),
        "clients": {
            c: score([(a, b) for a, b in all_pairs if a["agent"] == c]) for c in CLIENTS
        },
        "studies": {k: score(v) for k, v in groups.items()},
    }


if __name__ == "__main__":
    print(json.dumps(report(), indent=2))
