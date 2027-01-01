"""Paired whole sessions for OpenCode ask. Only --run spends free model quota.

This is separate from the MCP release study. No partial run receives a score.
"""

import argparse
import hashlib
import json
import random
import re
import subprocess
import tempfile
from itertools import product
from pathlib import Path

from cli_path import DEFAULT_BINARY
import compare
import opencode
import repairs
import sessions

USAGE = re.compile(
    r"opencode reported (\d+) tokens \((\d+) input including (\d+) cache reads, (\d+) output, (\d+) reasoning\)"
)
KEYS = ("model", "task", "repeat", "reader")
COUNTS = ("input_including_cache", "output", "reasoning")


def reader_usage(stderr):
    m = USAGE.fullmatch(stderr.strip())
    if not m:
        raise ValueError("missing reader metering")
    total, inputs, cached, out, reasoning = map(int, m.groups())
    if inputs <= 0 or cached > inputs or inputs + out + reasoning != total:
        raise ValueError("inconsistent reader metering")
    return {
        "input_including_cache": inputs,
        "output": out,
        "reasoning": reasoning,
        "tool_calls": 0,
        "reported_cost": 0,
    }


def trial(binary, job, expected, live):
    model, i, _, reader = job
    if model not in sessions.MODELS or i not in sessions.TASKS:
        raise ValueError("unknown task or model")
    with tempfile.TemporaryDirectory(prefix="ts-oc-pair-") as tmp:
        home = Path(tmp)
        root = home / "project"
        root.mkdir()
        prompt, check, exact = sessions.task(root, i)
        fixture = repairs.digest(root)
        env = sessions.isolated_env(home)
        env["TMPDIR"] = tmp
        row = {
            **dict(zip(KEYS, job, strict=True)),
            "fixture": fixture,
            "family": sessions.FAMILIES[i],
        }
        if reader:
            cmd = [binary, "ask", "opencode", "--model", model, "--task", prompt]
            draft = subprocess.run(
                [*cmd, "--preview"],
                env=env,
                cwd=root,
                capture_output=True,
                text=True,
                timeout=15,
                check=True,
            )
            fingerprint = hashlib.sha256(draft.stdout.encode()).hexdigest()
            match = re.search(r"--send ([a-f0-9]{32})\n?$", draft.stderr)
            if (
                fingerprint != expected
                or not match
                or not draft.stdout.endswith("\nTask\n" + prompt + "\n")
            ):
                raise ValueError("unreviewed synthetic prompt")
            row["prompt_digest"] = fingerprint
            if not live:
                return row
            run = subprocess.run(
                [*cmd, "--send", match[1]],
                env=env,
                cwd=root,
                capture_output=True,
                text=True,
                timeout=330,
                check=False,
            )
            if "free model limit reached" in run.stderr:
                raise RuntimeError("provider.free-limit")
            if run.returncode:
                raise RuntimeError("reader failed")
            row.update(reader_usage(run.stderr))
            answer = run.stdout
        elif live:
            data = opencode.run(
                root, model, prompt + " Do not modify files or run commands.", env=env
            )
            answer = data["answer"]
            row.update({k: data[k] for k in COUNTS + ("reported_cost",)})
            row["tool_calls"] = len(data["calls"])
        else:
            return row
        if repairs.digest(root) != fixture:
            raise ValueError("unexpected fixture change")
        try:
            row["passed"] = bool(check(answer))
        except (ArithmeticError, SyntaxError, ValueError, KeyError):
            row["passed"] = False
        row["format_ok"] = bool(exact(answer))
        return row


def schedule():
    rng = random.Random(82354)
    pairs = list(product(sessions.MODELS, sessions.TASKS, range(3)))
    rng.shuffle(pairs)
    return [(*key, reader) for key in pairs for reader in rng.sample([False, True], 2)]


def report(rows, prompts):
    index = {tuple(r[k] for k in KEYS): r for r in rows}
    if len(index) != len(rows) or set(index) != set(schedule()):
        raise ValueError("require every paired session exactly once")
    for r in rows:
        if (
            "failure" in r
            or type(r["reader"]) is not bool
            or type(r["task"]) is not int
            or type(r["repeat"]) is not int
            or r["family"] != sessions.FAMILIES[r["task"]]
            or not r["fixture"]
            or type(r["passed"]) is not bool
            or type(r["format_ok"]) is not bool
            or any(type(r[k]) is not int or r[k] < 0 for k in COUNTS + ("tool_calls",))
            or r["input_including_cache"] == 0
            or r["reported_cost"] != 0
            or r["reader"]
            and (r["tool_calls"] or r["prompt_digest"] != prompts[r["task"]])
        ):
            raise ValueError("incomplete or invalid session")
    regressions = format_losses = saved90 = 0
    for key in product(sessions.MODELS, sessions.TASKS, range(3)):
        a, b = (index[*key, on] for on in (False, True))
        if a["fixture"] != b["fixture"]:
            raise ValueError("mismatched fixtures")
        regressions += int(a["passed"] and not b["passed"])
        format_losses += int(a["format_ok"] and not b["format_ok"])
        saved90 += int(
            a["passed"] and b["passed"] and 10 * compare.total(b) <= compare.total(a)
        )
    families = compare.evaluate_workflows(index, usage_key="reader")
    covered = sum(f["covered"] for f in families.values())
    before, after = (
        sum(compare.total(r) for r in rows if r["reader"] == enabled)
        for enabled in (False, True)
    )
    passed = [
        sum(r["passed"] for r in rows if r["reader"] == enabled)
        for enabled in (False, True)
    ]
    return {
        "native_and_reader_tokens": [before, after],
        "reduction": 1 - after / before,
        "passed": passed,
        "both_passed_saved_90": saved90,
        "pairs": len(rows) // 2,
        "regressions": regressions,
        "format_regressions": format_losses,
        "workflow_coverage": covered / len(families),
        "families": families,
    }


def prompts():
    data = json.loads(Path(__file__).with_name("opencode-requests.json").read_text())
    return {r["task"]: r["prompt_digest"] for r in data["rows"]}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument(
        "--run",
        action="store_true",
        help="submit up to 288 synthetic free-model requests",
    )
    modes.add_argument(
        "--report", type=Path, help="read a complete JSONL trial instead"
    )
    opts = parser.parse_args()
    expected = prompts()
    if opts.report:
        print(
            json.dumps(
                report(
                    [json.loads(line) for line in opts.report.read_text().splitlines()],
                    expected,
                ),
                indent=2,
            )
        )
    else:
        binary = opts.binary.resolve(strict=True)
        if opts.run:
            with tempfile.TemporaryDirectory(prefix="ts-oc-check-") as tmp:
                catalog = subprocess.check_output(
                    ["opencode", "models", "--standalone"],
                    env=sessions.isolated_env(Path(tmp)),
                    cwd=tmp,
                    text=True,
                    timeout=90,
                )
                if not set(sessions.MODELS) <= set(catalog.splitlines()):
                    raise SystemExit("free models unavailable")
        for job in schedule():
            if not opts.run and (job[2] != 0 or not job[3]):
                continue
            try:
                item = trial(binary, job, expected[job[1]], opts.run)
            except (RuntimeError, ValueError, subprocess.SubprocessError) as exc:
                reason = (
                    "provider.free-limit"
                    if str(exc) == "provider.free-limit"
                    else type(exc).__name__
                )
                print(
                    json.dumps(
                        {**dict(zip(KEYS, job, strict=True)), "failure": reason}
                    ),
                    flush=True,
                )
                raise SystemExit("stopped on " + reason) from None
            print(json.dumps(item), flush=True)
            if item.get("reported_cost", 0) != 0:
                raise SystemExit("unexpected nonzero cost")
