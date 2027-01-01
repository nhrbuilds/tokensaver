"""Replay the grouped short-answer study. Only --run contacts a provider."""

import argparse
import json
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import grouped
import repairs

# Stages are kept separate. Packet repeats only the prepared arm of array.
CLAUDE = [("workflows", i) for i in (1, 3, 5)] + [("checkout", 1)]
OTHER = [("workflows", i) for i in (0, 2, 4)]
GROUPS = {
    "reader": CLAUDE,
    "array": CLAUDE,
    "packet": CLAUDE,
    "remaining": OTHER,
    "codex": OTHER + [("checkout", 0)],
    "codex_guided": OTHER + [("checkout", 0)],
    "codex_trace": OTHER + [("checkout", 0)],
    "codex_final": OTHER + [("checkout", 0)],
}


def schedule(stage):
    for suite, i in GROUPS[stage]:
        first = (i // 2 + i % 2) % 2 == 0
        for enabled in (
            (True,)
            if stage in ("packet", "codex_guided", "codex_trace", "codex_final")
            else (first, not first)
        ):
            yield suite, i, enabled


def generate(binary, stage, live):
    for suite, i, enabled in schedule(stage):
        yield grouped.trial(
            binary,
            i,
            enabled,
            live,
            False,
            "medium" if stage.startswith("codex") else "low",
            suite,
            stage == "reader",
            experiment=stage,
        )


def validate(stage, rows):
    schedule_set = set(schedule(stage))
    client = "codex" if stage.startswith("codex") else "claude"
    for r in rows:
        k = r["suite"], r["group"], r["enabled"]
        if k not in schedule_set:
            raise ValueError("duplicate or unexpected run")
        schedule_set.remove(k)
        tasks = (grouped.GROUPS if k[0] == "workflows" else grouped.CHECKOUT)[k[1]]
        if (
            r["agent"] != client
            or r.get("trace_branch", False)
            is not (stage in ("codex_trace", "codex_final"))
            or r.get("verify_edits", False) is not (stage == "codex_final")
            or r.get("codex_guidance", False) is not (stage == "codex_guided")
            or r["model"] != repairs.MODELS[client]
            or r["effort"] != ("medium" if client == "codex" else "low")
            or r.get("reader", False) is not (client == "claude")
            or r.get("array", False) is not (stage != "reader")
            or r["one_line"] is not (stage == "reader")
            or type(k[2]) is not bool
            or type(k[1]) is not int
            or r["prepared"] is not k[2]
            or not r["fixture"]
            or r.get("packet", False) is not (k[2] and stage in ("packet", "remaining"))
            or (r.get("packet") and r["tools"])
            or r["tasks"] != list(tasks)
            or len(r["passed"]) != len(tasks)
            or any(type(v) is not bool for v in r["passed"])
            or any(
                type(r[k]) is not int or r[k] < 0
                for k in ("input", "output", "total", "cache_read")
            )
            or r["input"] <= 0
            or r["input"] + r["output"] != r["total"]
            or r["cache_read"] > r["input"]
        ):
            raise ValueError("invalid session accounting or options")
        if stage != "reader":
            ok, n = r["format_ok"], r["unresolved"]
            if (
                type(ok) is not bool
                or (not ok and (n is not None or any(r["passed"])))
                or (
                    ok
                    and (type(n) is not int or not 0 <= n <= r["passed"].count(False))
                )
            ):
                raise ValueError("inconsistent answer format")
    if schedule_set:
        raise ValueError("missing session")


def compare(rows):
    bykey = {(r["suite"], r["group"], r["enabled"]): r for r in rows}
    pairs = []
    for native in rows:
        if native["enabled"]:
            continue
        prepared = bykey[native["suite"], native["group"], True]
        if any(
            native.get(k) != prepared.get(k)
            for k in ("model", "effort", "fixture", "tasks", "reader", "array")
        ):
            raise ValueError("mismatched controls")
        pairs.append((native, prepared))
    if not pairs or len(pairs) * 2 != len(rows) or len(bykey) != len(rows):
        raise ValueError("unpaired runs")
    answers = [
        (x, y) for a, b in pairs for x, y in zip(a["passed"], b["passed"], strict=True)
    ]

    def totals(cost):
        return [sum(cost(r) for r in arm) for arm in zip(*pairs, strict=True)]

    before, after = totals(lambda r: r["total"])
    threshold = [10 * b["total"] <= a["total"] for a, b in pairs]
    return {
        "groups": len(pairs),
        "questions": len(answers),
        "tokens": [before, after],
        "saved_percent": round(100 * (1 - after / before), 2),
        "median_percent": round(
            100 * median(1 - b["total"] / a["total"] for a, b in pairs), 2
        ),
        "excluding_cache_reads": totals(lambda r: r["total"] - r["cache_read"]),
        "passed": totals(lambda r: sum(r["passed"])),
        "regressions": sum(x and not y for x, y in answers),
        "tools": totals(lambda r: len(r["tools"])),
        "smaller_and_all_passed": sum(
            b["total"] < a["total"] and all(b["passed"]) for a, b in pairs
        ),
        "saved_90": sum(threshold),
        "saved_90_and_both_passed": sum(
            hit and all(a["passed"] + b["passed"])
            for hit, (a, b) in zip(threshold, pairs, strict=True)
        ),
    }


def report(data):
    for stage in GROUPS:
        validate(stage, data[stage])
    packet = [r for r in data["array"] if not r["enabled"]] + data["packet"]
    return {
        key: compare(rows)
        for key, rows in {
            "claude_numbered": data["reader"],
            "claude_array": data["array"],
            "claude_packet_repeat": packet,
            "claude_packet_remaining": data["remaining"],
            "claude_packet_combined": packet + data["remaining"],
            "claude_packet_workflows": [
                r for r in packet + data["remaining"] if r["suite"] == "workflows"
            ],
            "claude_packet_checkout": [r for r in packet if r["suite"] == "checkout"],
            "codex_array": data["codex"],
            "codex_final": [r for r in data["codex"] if not r["enabled"]]
            + data["codex_final"],
            "codex_trace": [r for r in data["codex"] if not r["enabled"]]
            + data["codex_trace"],
            "codex_guided": [r for r in data["codex"] if not r["enabled"]]
            + data["codex_guided"],
        }.items()
    }


def recorded():
    return json.loads(Path(__file__).with_name("answer-packets.json").read_text())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--run", choices=GROUPS)
    action.add_argument("--dry-run", choices=GROUPS)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    args = parser.parse_args()
    if args.run or args.dry_run:
        for row in generate(
            args.binary.resolve(), args.run or args.dry_run, bool(args.run)
        ):
            print(json.dumps(row), flush=True)
    else:
        print(json.dumps(report(recorded()), indent=2))
