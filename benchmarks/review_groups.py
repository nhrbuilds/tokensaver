"""Measure reviewed Codex batches. Only --run invokes a paid client."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path
from statistics import median

import answer_groups
import function_edits
import grouped
import repairs
import sessions
import standalone

PAIRS = ((0, 2), (1, 4), (3, 5))


def controls():
    data = answer_groups.recorded()
    answer_groups.report(data)
    return [r for r in data["initial"] if r["agent"] == "codex" and not r["enabled"]]


def decode_review(text, count):
    items = json.loads(text)
    if not isinstance(items, list) or len(items) != count:
        raise ValueError("wrong review length")
    for item in items:
        if (
            not isinstance(item, dict)
            or set(item) != {"answer", "quotes"}
            or not isinstance(item["answer"], str)
            or not isinstance(item["quotes"], list)
            or not 1 <= len(item["quotes"]) <= 8
            or not all(isinstance(s, str) and s.strip() for s in item["quotes"])
        ):
            raise ValueError("invalid review item")
    return json.dumps([v["answer"] for v in items])


def reviewed(binary, root, home, questions, live, evidence=None):
    args = [
        binary,
        "ask",
        "codex",
        "--review-json",
        "--effort",
        "medium",
        "--tasks-stdin",
    ]
    prompt = "\n".join(questions) + "\n"
    preview = subprocess.run(
        [*args, "--preview"],
        input=prompt,
        cwd=root,
        env=sessions.isolated_env(home),
        text=True,
        capture_output=True,
        check=True,
        timeout=30,
    )
    ids = re.findall(r"--send ([0-9a-f]{32})\b", preview.stderr)
    if (
        len(ids) != 1
        or not preview.stdout.startswith(f"TokenSaver questions {len(questions)}\n")
        or grouped.array_suffix(questions).split("\n\n")[0] not in preview.stdout
        or (evidence and evidence not in preview.stdout)
    ):
        raise ValueError("invalid preview")
    data = preview.stdout.encode()
    row = {"sent_bytes": len(data), "prompt_hash": hashlib.sha256(data).hexdigest()}
    if live:
        result = subprocess.run(
            [*args, "--send", ids[0]],
            check=False,
            cwd=root,
            input=prompt,
            text=True,
            capture_output=True,
            env={
                "HOME": str(Path.home()),
                "PATH": os.environ["PATH"],
                "LANG": "C.UTF-8",
                "TOKENSAVER_ANALYTICS": "off",
                "DISABLE_AUTOUPDATER": "1",
            },
            timeout=320,
        )
        row.update(function_edits.usage_from_send("codex", result.stderr))
        row["accepted"] = result.returncode == 0
        row["answer"] = (
            decode_review(result.stdout, len(questions)) if row["accepted"] else "[]"
        )
    return row


def original(binary, control, live):
    def invoke(agent, root, home, server, prompt, diagnostic, **kwargs):
        if (
            repairs.digest(root) != control["fixture"]
            or agent != "codex"
            or server
            or diagnostic
        ):
            raise ValueError("unexpected input")
        evidence, _, tail = prompt.partition("\n")[2].rpartition("\nQuestions\n")
        lines = tail.split("\n\n", 1)[0].splitlines()
        questions = [json.loads(line.partition(". ")[2]) for line in lines]
        if len(questions) != len(control["tasks"]) or not prompt.endswith(
            grouped.array_suffix(questions)
        ):
            raise ValueError("different questions")
        row = reviewed(binary, root, home, questions, live, evidence)
        row.setdefault("answer", "[]")
        if repairs.digest(root) != control["fixture"]:
            raise ValueError("fixture changed")
        return row

    row = grouped.trial(
        binary,
        control["group"],
        True,
        True,
        False,
        "medium",
        control["suite"],
        False,
        experiment="answers",
        client_override="codex",
        client_call=invoke,
    )
    if not row["prepared"] or row["tasks"] != control["tasks"]:
        raise ValueError("wrong group")
    row.pop("seconds")
    row.pop("prompt_bytes")
    if not live:
        for key in ("format_ok", "passed", "unresolved"):
            row.pop(key)
    return row


def prepare(tmp, root, pair):
    questions, checks = [], []
    for side, group in zip(("east", "west"), pair, strict=True):
        for i in grouped.GROUPS[group]:
            fixture = tmp / str(i)
            fixture.mkdir()
            q, check, _ = sessions.task(fixture, i)
            for path in fixture.iterdir():
                dest = root / side / path.name
                dest.parent.mkdir(exist_ok=True)
                if dest.exists():
                    raise ValueError("overlap")
                dest.write_bytes(path.read_bytes())
                q = q.replace(path.name, side + "/" + path.name)
            if i in (12, 13):
                name = q.split(" does ")[1].split()[0]
                q = (
                    f"In {side}/client.ts which status is checked explicitly by {name} and what string does it return FOR THAT STATUS?"
                    + q.split("?", 1)[1]
                )
            questions.append(q + grouped.READ_ONLY)
            checks.append(check)
    return questions, checks


def wide(binary, index, enabled, live):
    with tempfile.TemporaryDirectory(prefix="ts-wide-") as tmp:
        tmp = Path(tmp)
        root, home = tmp / "project", tmp / "home"
        root.mkdir()
        home.mkdir()
        questions, checks = prepare(tmp, root, PAIRS[index])
        if len(questions) != 8:
            raise ValueError("wrong group size")
        row = {"group": index, "enabled": enabled, "fixture": repairs.digest(root)}
        if enabled:
            row.update(reviewed(binary, root, home, questions, live))
            if live:
                answer = row.pop("answer")
        else:
            prompt = grouped.array_suffix(questions)
            row["sent_bytes"] = len(prompt.encode())
            if live:
                cmd = standalone.native_command(
                    "codex", home, answer_groups.native_rules(), effort="medium"
                )
                result = standalone.run_client(cmd, "codex", root, prompt)
                answer = result["answer"]
                row.update(
                    {k: result[k] for k in ("input", "cache_read", "output", "total")}
                )
        if live:
            parts = grouped.array_answers(answer, 8)
            row["format_ok"] = parts is not None
            row["passed"] = [
                grouped.graded(check, value)
                for check, value in zip(checks, parts or [None] * 8, strict=True)
            ]
        if repairs.digest(root) != row["fixture"]:
            raise ValueError("fixture changed")
        return row


def schedule():
    for i in range(len(PAIRS)):
        for enabled in (bool(i % 2), not bool(i % 2)):
            yield i, enabled


def runs(binary, live):
    for control in controls():
        yield original(binary, control, live)
    for i, on in schedule():
        yield wide(binary, i, on, live)


def recorded():
    return json.loads(Path(__file__).with_name("review-groups.json").read_text())


def compare(pairs):
    before = after = baseline = used = 0
    lost = passed = original_passed = complete = questions = 0
    savings = []
    for native, prepared in pairs:
        count = len(native["passed"])
        for r in (native, prepared):
            if (
                len(r["passed"]) != count
                or any(type(x) is not bool for x in r["passed"])
                or any(
                    type(r[k]) is not int
                    for k in ("input", "cache_read", "output", "total")
                )
                or not 0 <= r["cache_read"] <= r["input"]
                or r["input"] <= 0
                or r["output"] <= 0
                or r["total"] != r["input"] + r["output"]
                or type(r["format_ok"]) is not bool
                or (not r["format_ok"] and any(r["passed"]))
            ):
                raise ValueError("incorrect grading or usage")
        if prepared["accepted"] is not prepared["format_ok"]:
            raise ValueError("inconsistent validation")
        before += native["total"]
        after += prepared["total"]
        baseline += native["total"] - native["cache_read"]
        used += prepared["total"] - prepared["cache_read"]
        savings.append(100 * (1 - prepared["total"] / native["total"]))
        questions += count
        original_passed += sum(native["passed"])
        passed += sum(prepared["passed"])
        lost += sum(
            a and not b
            for a, b in zip(native["passed"], prepared["passed"], strict=True)
        )
        complete += all(prepared["passed"]) and prepared["total"] < native["total"]
    return {
        "questions": questions,
        "native": before,
        "prepared": after,
        "saved": round(100 * (1 - after / before), 2),
        "excluding_cache": round(100 * (1 - used / baseline), 2),
        "median": round(median(savings), 2),
        "groups": len(savings),
        "reached_90": sum(x >= 90 for x in savings),
        "cheaper_and_complete": complete,
        "correct": [original_passed, passed],
        "regressions": lost,
    }


def report(data):
    if set(data) != {"keys", "single", "multiple", "wide"}:
        raise ValueError("wrong stages")
    results = {}
    for stage in ("keys", "single", "multiple"):
        pairs = []
        for native, r in zip(controls(), data[stage], strict=True):
            if (
                any(
                    native[k] != r[k]
                    for k in (
                        "group",
                        "suite",
                        "fixture",
                        "tasks",
                        "effort",
                        "agent",
                        "model",
                    )
                )
                or r["enabled"] is not True
                or r["prepared"] is not True
            ):
                raise ValueError("unmatched group")
            pairs.append((native, r))
        results[stage] = compare(pairs)
    rows = {}
    for key, r in zip(schedule(), data["wide"], strict=True):
        if (
            type(r["group"]) is not int
            or type(r["enabled"]) is not bool
            or (r["group"], r["enabled"]) != key
            or len(r["passed"]) != 8
        ):
            raise ValueError("incorrect schedule")
        rows[key] = r
    pairs = []
    for i in range(len(PAIRS)):
        a, b = rows[i, False], rows[i, True]
        if a["fixture"] != b["fixture"]:
            raise ValueError("mismatched fixtures")
        pairs.append((a, b))
    results["wide"] = compare(pairs)
    return results


def verify(binary, data):
    report(data)
    rows = data["multiple"] + data["wide"]
    for r, preview in zip(rows, runs(binary, False), strict=True):
        if any(r.get(key) != value for key, value in preview.items()):
            raise ValueError("changed question, fixture or preview")
    print(f"Verified {len(rows)} offline inputs")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument(
        "--run",
        action="store_true",
        help="repeat the final seven prepared and six paired sessions",
    )
    args = parser.parse_args()
    if args.run and not args.binary:
        parser.error("--run requires --binary")
    data = recorded()
    if args.binary:
        binary = args.binary.resolve(strict=True)
        verify(binary, data)
    if args.run:
        for row in runs(binary, True):
            print(json.dumps(row), flush=True)
    else:
        print(json.dumps(report(data), indent=2))
