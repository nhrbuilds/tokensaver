"""Compare native editing with tool-free whole-file proposals. Only --run uses models."""

import argparse
import hashlib
import json
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import edits
import numbered_replay
import repairs
import session_summary

MODES = ("native", "exact", "numbered")


def cases(suite):
    if suite == "original":
        return (*edits.CASES, edits.MIGRATION)
    import new_edits

    return new_edits.CASES


def trial(binary, case, mode, live, *, free=False):
    if mode not in MODES:
        raise ValueError("unexpected comparison mode")
    numbered = mode == "numbered"
    prepared = mode != "native"
    with tempfile.TemporaryDirectory(prefix="ts-patch-study-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        for e in case.edits:
            (root / e.filename).write_text(e.source)
        fixture = repairs.digest(root)
        if prepared:
            prompt = edits.pipeline(binary, root, home, case, numbered=numbered)
            if not prompt:
                raise ValueError("cannot prepare fixture")
        else:
            prompt = (
                edits.task_for(case) + " Edit the files in place and reply briefly."
            )
        if live and free:
            usage = edits.invoke_free(root, home, prompt, prepared)
            reply = usage.pop("answer")
        elif live:
            usage = repairs.invoke(
                "claude",
                root,
                home,
                None,
                prompt,
                False,
                pipe=True,
                effort="low",
                edit=not prepared,
                patch_session=True,
            )
            reply = usage.pop("answer")
        else:
            if not prepared or edits.verify(root, case):
                raise ValueError("expected broken fixture")
            base = numbered_replay.base_from_prompt(prompt)
            exact_reply, numbered_reply = numbered_replay.reference_replies(
                case, root, base
            )
            reply = numbered_reply if numbered else exact_reply
            usage = {}
        failure = None
        if not edits.expected_files(root, case):
            failure = "unexpected files"
        elif prepared:
            if repairs.digest(root) != fixture:
                raise ValueError("proposal arm modified files")
            if reply.strip() == "[]":
                failure = "declined"
            elif not edits.pipeline(binary, root, home, case, reply, numbered=numbered):
                failure = "invalid proposal or diff"
        elif repairs.digest(root) == fixture:
            failure = "unchanged"
        applied = failure is None
        if applied and not edits.verify(root, case):
            failure = "behavior"
        if not live and (
            failure
            or not all(
                (root / e.filename).read_text()
                == e.source.replace(e.before, e.after, 1)
                for e in case.edits
            )
        ):
            raise ValueError("reference failed: " + case.name)
        return {
            **usage,
            "agent": "opencode" if free else "claude",
            "model": repairs.FREE if free else repairs.MODELS["claude"],
            "effort": None if free else "low",
            "case": case.name,
            "mode": mode,
            "fixture": fixture,
            "enabled": prepared,
            "files": len(case.edits),
            "prompt_bytes": len(prompt.encode()),
            "applied": applied,
            "failure": failure,
            "passed": failure is None,
        }


def schedule(index):
    # Rotate all three positions, independent of observed outcomes.
    return MODES[index % 3 :] + MODES[: index % 3]


def compare(rows, before, after):
    first = [r for r in rows if r["mode"] == before]
    second = [r for r in rows if r["mode"] == after]
    sample = session_summary.pairs(
        [{**r, "enabled": False} for r in first]
        + [{**r, "enabled": True} for r in second],
        "case",
        len(first),
    )
    result = session_summary.summarize(sample)
    result["both_passed_at_least_90"] = sum(
        a["passed"] and b["passed"] and b["total"] * 10 <= a["total"] for a, b in sample
    )
    result["model_outputs"] = [
        sum(r["output"] for r in side) for side in (first, second)
    ]
    result["failed_proposals"] = [r["case"] for r in second if not r["applied"]]
    result["behavior_failures"] = [
        r["case"] for r in second if r["applied"] and not r["passed"]
    ]
    if before == "native":
        # A sensitivity analysis, never credit a failed patch as a cheap win.
        with_retry = sum(
            b["total"] + (0 if b["passed"] else a["total"]) for a, b in sample
        )
        result["with_native_fallback_tokens"] = with_retry
        result["with_native_fallback_saved_percent"] = round(
            100 * (1 - with_retry / result["tokens"][0]), 2
        )
    return result


def fixture_id(case):
    h = hashlib.sha256()
    for e in sorted(case.edits, key=lambda e: e.filename):
        h.update(e.filename.encode() + b"\0" + e.source.encode())
    return h.hexdigest()


def report(data):
    def summary(rows):
        return {
            a + "_to_" + b: compare(rows, a, b)
            for a, b in (
                ("native", "numbered"),
                ("native", "exact"),
                ("exact", "numbered"),
            )
        }

    out = {}
    combined = []
    for suite in ("original", "fresh"):
        rows = data[suite]
        expected = [
            (case.name, len(case.edits), mode)
            for i, case in enumerate(cases(suite))
            for mode in schedule(i)
        ]
        if [(r["case"], r["files"], r["mode"]) for r in rows] != expected:
            raise ValueError("missing, duplicate or unexpected run")
        ids = {case.name: fixture_id(case) for case in cases(suite)}
        for r in rows:
            if (
                r["fixture"] != ids[r["case"]]
                or type(r["tools"]) is not list
                or r["agent"] != "claude"
                or r["model"] != "sonnet"
                or r["effort"] != "low"
                or r["enabled"] is not (r["mode"] != "native")
                or (r["enabled"] and r["tools"])
                or type(r["applied"]) is not bool
                or r["passed"] is not (r["failure"] is None)
                or r["applied"] is not (r["failure"] in (None, "behavior"))
                or any(
                    type(r[field]) is not int or r[field] < 0
                    for field in (
                        "total",
                        "input",
                        "output",
                        "cache_read",
                        "cache_write",
                    )
                )
                or r["cache_write"] + r["cache_read"] > r["input"]
            ):
                raise ValueError("invalid session metrics")
        out[suite] = summary(rows)
        combined.extend(rows)
    out["combined"] = summary(combined)
    return out


def mixed_sample(data):
    """Describe the two Sonnet studies together, once per native session."""
    import answer_packets

    edits_summary = report(data)["combined"]["native_to_exact"]
    questions = answer_packets.recorded()
    reads = answer_packets.report(questions)["claude_packet_combined"]
    # These are descriptive totals. Stages use distinct prompts and permissions.
    combined = {}
    for field in ("tokens", "excluding_cache_reads"):
        before, after = [
            x + y for x, y in zip(edits_summary[field], reads[field], strict=True)
        ]
        combined[field] = [before, after]
        combined[field + "_saved_percent"] = round(100 * (1 - after / before), 2)
    return {
        **combined,
        "sessions_per_side": reads["groups"] + edits_summary["pairs"],
        "cheaper_and_prepared_passed": reads["smaller_and_all_passed"]
        + edits_summary["cheaper_and_passed"],
        "both_passed_at_least_90": reads["saved_90_and_both_passed"]
        + edits_summary["both_passed_at_least_90"],
        "questions_passed": reads["passed"],
        "edits_passed": edits_summary["passed"],
    }


def free_pair():
    path = Path(__file__).with_name("patch-opencode.json")
    rows = json.loads(path.read_text())
    if [r["mode"] for r in rows] != ["native", "exact"]:
        raise ValueError("expected two completed free sessions")
    for r in rows:
        if (
            r["case"] != edits.MIGRATION.name
            or r["agent"] != "opencode"
            or r["model"] != repairs.FREE
            or r["usd"] != 0
            or r["enabled"] is not (r["mode"] == "exact")
            or (r["enabled"] and r["tools"])
            or type(r["passed"]) is not bool
            or r["fixture"] != fixture_id(edits.MIGRATION)
            or any(
                type(r[k]) is not int or r[k] < 0
                for k in ("input", "output", "reasoning", "total")
            )
            or r["total"] != r["input"] + r["output"] + r["reasoning"]
            or r["total"] <= 0
        ):
            raise ValueError("invalid free run")
    a, b = rows
    return {
        "tokens": [a["total"], b["total"]],
        "saved_percent": round(100 * (1 - b["total"] / a["total"]), 2),
        "passed": [a["passed"], b["passed"]],
    }


def recorded():
    return json.loads(Path(__file__).with_name("patch-sessions.json").read_text())


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    p.add_argument("--suite", choices=["original", "fresh"], default="original")
    p.add_argument("--run", action="store_true")
    p.add_argument(
        "--opencode-migration",
        action="store_true",
        help="only the migration case with the checked free OpenCode model",
    )
    p.add_argument("--recorded", action="store_true")
    args = p.parse_args()
    if args.recorded:
        if args.run:
            p.error("choose one action")
        data = recorded()
        print(
            json.dumps(
                {
                    **report(data),
                    "mixed_sonnet": mixed_sample(data),
                    "free_migration": free_pair(),
                },
                indent=2,
            )
        )
        return
    binary = args.binary.resolve(strict=True)
    if args.opencode_migration and args.run:
        edits.check_catalog()
    selected = (edits.MIGRATION,) if args.opencode_migration else cases(args.suite)
    for i, case in enumerate(selected):
        for mode in MODES[1:]:
            check = trial(binary, case, mode, False, free=args.opencode_migration)
            if not args.run:
                print(json.dumps(check), flush=True)
        if args.run:
            for mode in schedule(i):
                print(
                    json.dumps(
                        trial(binary, case, mode, True, free=args.opencode_migration)
                    ),
                    flush=True,
                )


if __name__ == "__main__":
    main()
