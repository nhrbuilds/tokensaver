"""Only --run starts paid requests. Each pair uses a fresh synthetic project."""

import argparse
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

import diff_sessions
import function_edits
import repairs
import sessions
import standalone


def fixture(root, case):
    lines = []
    if case == "queue":
        for i in range(640):
            lines.append(
                f"INFO event={i:04d} shard={i % 13} sequence={3200 + i * 3} wait_ms={5 + (i % 7) * 2} status=sent"
            )
            if i == 310:
                lines.append("ERROR lost lease on event=0310 at outbox.go:87")
        question = "Inspect queue.log. For event=0489 give shard, sequence and wait_ms. Then give the event ID and file:line mentioned in the lost lease error."
        want = "8|4667|17|0310|outbox.go:87"
        pinned = [lines[490], lines[311]]
    elif case == "rollout":
        for i in range(420):
            lines.extend(
                [
                    f"starting worker={i:04d} pool={i % 5} rev={645 - i}",
                    f"  completed in {i % 17 + 4}ms with {i % 6 + 1} batches",
                ]
            )
            if i == 239:
                lines.append("WARN pool delayed by 270ms on node raven")
        question = "Inspect rollout.log. For worker=0267 give the pool, rev, completion time in ms and batch count. Then give the node named in the warning and the delay in ms."
        want = "2|378|16|4|raven|270"
        pinned = [lines[535], lines[536], lines[480]]
    else:
        raise ValueError("unknown case")
    (root / (case + ".log")).write_text("\n".join(lines) + "\n")
    return (
        question
        + " Return only those fields in order separated by |, retaining zero padding. No spaces or units. Read only that log.",
        want,
        pinned,
    )


def trial(binary, case, agent, prepared, live):
    with tempfile.TemporaryDirectory(prefix="ts-cycle-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        question, want, pinned = fixture(root, case)
        row = {
            "case": case,
            "agent": agent,
            "model": repairs.MODELS[agent],
            "effort": "low",
            "prepared": prepared,
            "fixture": repairs.digest(root),
        }
        if prepared:
            args = [binary, "ask", agent, "--task", question]
            preview = subprocess.run(
                [*args, "--preview"],
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
                capture_output=True,
                check=False,
                timeout=25,
            )
            ids = re.findall(r"--send ([0-9a-f]{32})\b", preview.stderr)
            if (
                len(ids) != 1
                or preview.returncode
                or "[cycles " not in preview.stdout
                or any("> " + s + "\n" not in preview.stdout for s in pinned)
            ):
                raise ValueError("draft missing supporting lines: " + case)
            row["prompt_bytes"] = len(preview.stdout.encode())
            if live:
                result = subprocess.run(
                    [*args, "--send", ids[0]],
                    cwd=root,
                    env={
                        "HOME": str(Path.home()),
                        "PATH": os.environ["PATH"],
                        "TOKENSAVER_ANALYTICS": "off",
                        "DISABLE_AUTOUPDATER": "1",
                        "LANG": "C.UTF-8",
                    },
                    text=True,
                    capture_output=True,
                    check=False,
                    timeout=320,
                )
                row.update(function_edits.usage_from_send(agent, result.stderr))
                answer = result.stdout.strip() if result.returncode == 0 else ""
        else:
            row["prompt_bytes"] = len(question.encode())
            if live:
                cmd = standalone.native_command(agent, home, diff_sessions.RULES)
                metrics = standalone.run_client(cmd, agent, root, question)
                answer = metrics.pop("answer").strip()
                row.update(
                    {
                        key: metrics[key]
                        for key in ("total", "input", "output", "cache_read")
                    }
                )
        if row["fixture"] != repairs.digest(root):
            raise ValueError("changed fixture")
        if live:
            row["passed"] = answer == want
        return row


def schedule():
    for case in ("queue", "rollout"):
        for agent in ("codex", "claude"):
            first = (case == "queue") == (agent == "codex")
            for prepared in (first, not first):
                yield case, agent, prepared


def recorded():
    return json.loads(Path(__file__).with_name("cycle-sessions.json").read_text())


def final_rows(data):
    if set(data) != {"initial", "aligned"}:
        raise ValueError("incorrect stages")
    rows = []
    reviews = iter(data["aligned"])
    for (case, agent, prepared), r in zip(schedule(), data["initial"], strict=True):
        if r["case"] != case or r["agent"] != agent or r["prepared"] is not prepared:
            raise ValueError("different cases")
        if case == "rollout" and prepared:
            replacement = next(reviews, None)
            if replacement is None or any(
                replacement[k] != r[k]
                for k in ("case", "agent", "fixture", "model", "effort", "prepared")
            ):
                raise ValueError("unmatched follow-up")
            r = replacement
        rows.append(r)
    if next(reviews, None) is not None:
        raise ValueError("extra follow-up")
    return rows


def summary(rows):
    groups = {}
    for (case, agent, prepared), r in zip(schedule(), rows, strict=True):
        if (
            r["case"] != case
            or r["agent"] != agent
            or r["model"] != repairs.MODELS[agent]
            or r["effort"] != "low"
            or r["prepared"] is not prepared
            or type(r["passed"]) is not bool
            or any(
                type(r[k]) is not int
                for k in ("input", "cache_read", "output", "total")
            )
            or r["input"] <= 0
            or r["output"] <= 0
            or not 0 <= r["cache_read"] <= r["input"]
            or r["total"] != r["input"] + r["output"]
        ):
            raise ValueError("unexpected session")
        groups.setdefault((case, agent), {})[prepared] = r
    result = {}
    for client in ("codex", "claude", "all"):
        pairs = [
            pair
            for (_, agent), pair in groups.items()
            if agent == client or client == "all"
        ]
        if any(p[True]["fixture"] != p[False]["fixture"] for p in pairs):
            raise ValueError("different fixtures")
        totals, uncached, correct = [], [], []
        for arm in (False, True):
            totals.append(sum(p[arm]["total"] for p in pairs))
            uncached.append(totals[-1] - sum(p[arm]["cache_read"] for p in pairs))
            correct.append(sum(p[arm]["passed"] for p in pairs))
        result[client] = {
            "total": totals,
            "uncached": uncached,
            "correct": correct,
            "saved": round(100 * (1 - totals[1] / totals[0]), 2),
            "saved_uncached": round(100 * (1 - uncached[1] / uncached[0]), 2),
            "reached_90": sum(
                p[True]["total"] * 10 <= p[False]["total"] for p in pairs
            ),
        }
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument("--run", choices=["codex", "claude"])
    args = parser.parse_args()
    if args.run and not args.binary:
        parser.error("--run requires --binary")
    data = recorded()
    final = final_rows(data)
    if not args.run:
        print(
            json.dumps(
                {"initial": summary(data["initial"]), "aligned": summary(final)},
                indent=2,
            )
        )
    if args.binary:
        binary = args.binary.resolve(strict=True)
        for job, r in zip(schedule(), final, strict=True):
            if args.run and args.run != job[1]:
                continue
            row = trial(binary, *job, live=False)
            if any(r[k] != v for k, v in row.items()):
                raise ValueError("changed input")
            if args.run:
                print(json.dumps(trial(binary, *job, live=True)), flush=True)
