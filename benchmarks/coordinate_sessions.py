"""Replay structured proposals locally. Only --run sends synthetic tasks to providers."""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import line_behavior
import line_edits as lines
import repairs
import sessions
import standalone
import workflows


def reference(case, root, header, mode):
    base = header.split()[2]
    original = json.loads(lines.proposal(case, root, base))
    changes = []
    for target, line, new in original[1:]:
        edit = {"target": target}
        if mode == "match":
            text = case.sources[lines.targets(case)[target - 1]].splitlines()[line - 1]
            prefix = text[: len(text) - len(text.lstrip(" \t"))]
            if any(s and not s.startswith(prefix) for s in new):
                raise ValueError("reference requires a dedent")
            edit.update(line=line, relative=[s.removeprefix(prefix) for s in new])
        elif mode == "exact":
            text = case.sources[lines.targets(case)[target - 1]].splitlines()[line - 1]
            edit.update(old=[text], new=new)
        else:
            edit.update(first=line, last=line, new=new)
        changes.append(edit)
    return json.dumps({"base": base, "edits": changes})


def migration(binary, case, mode, live):
    with tempfile.TemporaryDirectory(prefix="ts-coordinate-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        home.mkdir()
        lines.write_project(root, case)
        fixture = repairs.digest(root)
        options = {
            "match": lines.match_flags(case),
            "numbered": ["--numbered"],
            "exact": [],
        }[mode]

        def patch(action, *args, reply=""):
            return subprocess.run(
                [
                    binary,
                    "patch",
                    action,
                    *args,
                    "--structured",
                    *options,
                    *lines.targets(case),
                ],
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
                input=reply,
                capture_output=True,
                timeout=20,
                check=False,
            )

        prompt = patch("prompt", "--task", lines.task_for(case))
        if prompt.returncode:
            raise ValueError(prompt.stderr)
        usage = {}
        if live:
            usage = standalone.call(
                "codex", root, prompt.stdout, "structured", "medium"
            )
            answer = usage.pop("answer")
            usage.update(agent="codex", model=repairs.MODELS["codex"], effort="medium")
        else:
            usage["reference"] = True
            answer = reference(case, root, prompt.stdout.partition("\n")[0], mode)
        if fixture != repairs.digest(root):
            raise ValueError("modified fixture")
        diff = patch("diff", reply=answer)
        applied = diff.returncode == 0 and lines.apply_diff(root, diff.stdout, home)
        failure = line_behavior.diagnose(root, case) if applied else "invalid"
        if not live and (
            failure
            or not lines.exact_expected(root, case, lines.expected_contents(case))
        ):
            raise ValueError(f"reference failed for {case.name} {mode}: {failure}")
        return {
            **usage,
            "case": case.name,
            "mode": mode,
            "fixture": fixture,
            "applied": applied,
            "failure": failure,
            "passed": failure is None,
        }


def question(binary, task, live):
    def pair(agent, root, home, server, prompt, diagnostic, *, pipe):
        before = repairs.digest(root)
        usage = standalone.call(agent, root, prompt, "pair", "low")
        if repairs.digest(root) != before:
            raise ValueError("modified fixture")
        return usage

    row = workflows.trial(binary, task, True, live, client_call=pair)
    if not row["prepared"]:
        raise ValueError("question did not prepare")
    return row


def recorded():
    return json.loads(Path(__file__).with_name("coordinate-sessions.json").read_text())


def report(data):
    fixtures = {}
    for case in lines.CASES:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            lines.write_project(root, case)
            fixtures[case.name] = repairs.digest(root)
    controls = standalone.previous()

    def score(rows, keys, questions):
        seen = set()
        for r in rows:
            key = r["task"] if questions else (r["case"], r["mode"])
            if key in seen or key not in keys:
                raise ValueError("wrong task or duplicate result")
            seen.add(key)
            if questions:
                control = controls[f"workflows/{key}"][0]
                expected = control["fixture"]
                if (
                    r["agent"] != control["agent"]
                    or r["model"] != control["model"]
                    or not r["prepared"]
                ):
                    raise ValueError("unmatched client")
            else:
                expected = fixtures[r["case"]]
                if (r["agent"], r["model"], r["effort"]) != (
                    "codex",
                    repairs.MODELS["codex"],
                    "medium",
                ):
                    raise ValueError("unmatched migration client")
                if type(r["applied"]) is not bool or r["passed"] != (
                    r["applied"] and r["failure"] is None
                ):
                    raise ValueError("inconsistent migration result")
            if (
                r.get("reference", False)
                or r["fixture"] != expected
                or r["tools"]
                or type(r["passed"]) is not bool
                or any(
                    type(r[k]) is not int or r[k] < 0
                    for k in ("input", "output", "cache_read", "total")
                )
                or not 0 <= r["cache_read"] <= r["input"]
                or not r["input"]
                or r["input"] + r["output"] != r["total"]
            ):
                raise ValueError("unmatched or invalid usage")
        if seen != keys:
            raise ValueError("missing results")
        return {
            "calls": len(rows),
            "passed": sum(row["passed"] for row in rows),
            "tokens": sum(row["total"] for row in rows),
        }

    keys = {(name, mode) for name in fixtures for mode in ("match", "numbered")}
    delay = {("delay-units", mode) for mode in ("match", "numbered")}
    scores = {
        "exact": score(data["exact"], {(name, "exact") for name in fixtures}, False),
        "coordinate_pilot": score(data["coordinate_pilot"], delay, False),
        "indentation_pilot": score(
            data["indentation_pilot"], {("delay-units", "match")}, False
        ),
        "pair": score(data["pair"], {12, 13}, True),
        "trace_attempt": score(data["trace_attempt"], {12, 13}, True),
        "initial": score(data["initial"], keys, False),
        "review": score(data["review"], keys, False),
    }

    if set(data) != set(scores):
        raise ValueError("unexpected study arm")
    return scores


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--recorded", action="store_true")
    group.add_argument("--run", choices=("pair", "migrations", "exact"))
    opts = parser.parse_args()
    if opts.recorded:
        print(json.dumps(report(recorded()), indent=2))
        return
    binary = opts.binary.resolve(strict=True)
    if opts.run in (None, "pair"):
        for i in (13, 12):
            print(json.dumps(question(binary, i, bool(opts.run))), flush=True)
    if opts.run in (None, "migrations"):
        for idx in (0, 1):
            for j, case in enumerate(lines.CASES):
                mode = ("numbered", "match")[(idx + j) % 2]
                print(
                    json.dumps(migration(binary, case, mode, bool(opts.run))),
                    flush=True,
                )

    if opts.run in (None, "exact"):
        for case in lines.CASES:
            print(
                json.dumps(migration(binary, case, "exact", bool(opts.run))), flush=True
            )


if __name__ == "__main__":
    main()
