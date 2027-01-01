"""Measure first prompts selected solely from the unmodified task.

Each of the 24 existing tasks belongs to one agent, split within each family.
Only --run makes provider requests. Keep both arms, including prep failures.
"""

import argparse
import json
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import repairs
import sessions

CLIENTS = ("codex", "claude")


def client(i):
    return CLIENTS[(i + i // 2) % 2]


def trial(binary, i, enabled, live, diagnose=False, *, client_call=None):
    agent = client(i)
    row = {
        "task": i,
        "family": sessions.FAMILIES[i],
        "agent": agent,
        "model": repairs.MODELS[agent],
        "enabled": enabled,
    }
    with tempfile.TemporaryDirectory(prefix="ts-coverage-run-") as tmp:
        root, home, verify = [Path(tmp) / name for name in ("project", "home", "verify")]
        for path in (root, home, verify):
            path.mkdir()
        prompt, _, _ = sessions.task(root, i)
        _, check, exact = sessions.task(verify, i)
        row["fixture"] = repairs.digest(root)
        prompt += " Read project files only. Do not edit files, run commands that change state, or access the network."
        start = time.monotonic()
        if enabled:
            run = subprocess.run(
                [str(binary), "brief", "--auto", "--agent", agent, "--task", prompt],
                cwd=root,
                env=sessions.isolated_env(home),
                capture_output=True,
                text=True,
                check=False,
                timeout=30,
            )
            row["prepared"] = run.returncode == 0 and run.stdout.endswith("\nTask\n" + prompt + "\n")
            if row["prepared"]:
                prompt = run.stdout
        else:
            row["prepared"] = False
        row["prompt_bytes"] = len(prompt.encode())
        if not live:
            return row
        result = (client_call or repairs.invoke)(
            agent, root, home, None, prompt, False, pipe=True
        )
        row["seconds"] = round(time.monotonic() - start, 2)
        answer = result.pop("answer")
        row.update(result)
        try:
            row["passed"] = bool(check(answer))
        except (KeyError, SyntaxError, ValueError, ArithmeticError):
            row["passed"] = False
        row["exact"] = bool(exact(answer))
        if diagnose:
            print(i, enabled, repr(answer[:240]), file=sys.stderr)
        return row


def compare(rows):
    pairs = {}
    for row in rows:
        i, on = row["task"], row["enabled"]
        if (
            type(i) is not int
            or i not in sessions.TASKS
            or type(on) is not bool
            or row["agent"] != client(i)
            or row["family"] != sessions.FAMILIES[i]
            or row["model"] != repairs.MODELS[client(i)]
            or type(row["passed"]) is not bool
            or type(row["prepared"]) is not bool
            or (not on and row["prepared"])
            or any(
                type(row[k]) is not int or row[k] < 0 for k in ("input", "output", "total", "cache_read")
            )
            or row["cache_read"] > row["input"]
            or row["input"] <= 0
            or row["input"] + row["output"] != row["total"]
            or (i, on) in pairs
        ):
            raise ValueError("invalid or duplicate measurement")
        pairs[i, on] = row
    if len(pairs) != 2 * len(sessions.TASKS):
        raise ValueError("incomplete schedule")
    groups = {}
    for i in sessions.TASKS:
        a, b = pairs[i, False], pairs[i, True]
        if not a["fixture"] or a["fixture"] != b["fixture"]:
            raise ValueError("fixture mismatch")
        for group in ("all", client(i), a["family"]):
            g = groups.setdefault(
                group,
                {
                    "pairs": 0,
                    "prepared": 0,
                    "native": 0,
                    "auto": 0,
                    "native_without_read_cache": 0,
                    "auto_without_read_cache": 0,
                    "native_tool_calls": 0,
                    "auto_tool_calls": 0,
                    "correct_native": 0,
                    "correct_auto": 0,
                    "regressions": 0,
                    "correct_and_cheaper": 0,
                    "wins": 0,
                    "wins90": 0,
                    "reductions": [],
                },
            )
            g["pairs"] += 1
            g["prepared"] += b["prepared"]
            g["native"] += a["total"]
            g["auto"] += b["total"]
            g["native_without_read_cache"] += a["total"] - a["cache_read"]
            g["auto_without_read_cache"] += b["total"] - b["cache_read"]
            g["native_tool_calls"] += len(a["tools"])
            g["auto_tool_calls"] += len(b["tools"])
            g["correct_native"] += a["passed"]
            g["correct_auto"] += b["passed"]
            g["regressions"] += a["passed"] and not b["passed"]
            g["reductions"].append(100 * (1 - b["total"] / a["total"]))
            useful = b["passed"] and b["prepared"] and b["total"] < a["total"]
            g["correct_and_cheaper"] += useful
            if a["passed"] and useful:
                g["wins"] += 1
                g["wins90"] += 10 * b["total"] <= a["total"]
    for g in groups.values():
        changes = g.pop("reductions")
        g["cheaper"] = sum(change > 0 for change in changes)
        g["median_percent"] = round(median(changes), 2)
        g["win_percent"] = round(100 * g["wins"] / g["pairs"], 2)
        g["saved_percent"] = round(100 * (1 - g["auto"] / g["native"]), 2)
    return groups


def recorded(stage):
    data = json.loads(Path(__file__).with_suffix(".json").read_text())
    if stage == "pilot":
        return data["pilot"]
    native = [r for r in data["pilot"] if not r["enabled"]]
    if stage == "reuse":
        return native + json.loads(Path(__file__).with_name("prompt-reuse.json").read_text())
    if stage == "revision":
        return native + data["revision"]
    return native + [r for r in data["revision"] if r["agent"] == "codex"] + data["claude_recheck"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--run", choices=CLIENTS, help="send 12 paired tasks to this client")
    action.add_argument("--report", type=Path, nargs="+", help="evaluate both completed client files")
    action.add_argument(
        "--recorded", choices=("pilot", "revision", "final", "reuse"), help="score checked-in runs offline"
    )
    parser.add_argument("--arm", choices=("native", "auto"), help="repeat only one side of the schedule")
    parser.add_argument("--task", type=int, choices=sessions.TASKS, action="append")
    parser.add_argument("--diagnose", action="store_true", help="show short fixture answers on stderr")
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    args = parser.parse_args()
    if args.report or args.recorded:
        rows = (
            recorded(args.recorded)
            if args.recorded
            else [json.loads(line) for path in args.report for line in path.read_text().splitlines()]
        )
        print(json.dumps(compare(rows), indent=2))
        return
    if args.arm and not args.run:
        parser.error("--arm requires --run")
    for i in sessions.TASKS:
        if args.task and i not in args.task:
            continue
        if args.run and client(i) != args.run:
            continue
        first = bool((i // 2 + CLIENTS.index(client(i))) % 2)
        for enabled in (first, not first) if args.run else (True,):
            if args.arm and enabled != (args.arm == "auto"):
                continue
            print(
                json.dumps(trial(args.binary.resolve(), i, enabled, bool(args.run), args.diagnose)),
                flush=True,
            )


if __name__ == "__main__":
    main()
