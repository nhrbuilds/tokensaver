"""Compare native grouped questions and automatic briefs. Only --run sends prompts."""

import argparse
import json
import re
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import checkout
import repairs
import sessions
import workflows

# Same task and client assignments as workflows.py. No two members of a
# group write the same fixture path. Each group is one read-only project.
GROUPS = (
    (0, 4, 8, 11),
    (1, 5, 9, 10),
    (3, 7, 12, 15),
    (2, 6, 13, 14),
    (16, 19, 20, 23),
    (17, 18, 21, 22),
)
CHECKOUT = (tuple(range(len(checkout.CASES))),) * 2
FORMAT = (
    "Answer each question independently in order. Number each answer (1., 2., ...). "
    "Follow each requested format after the number. Check conditions and exceptions. "
    "If evidence is insufficient, read the relevant source or say what is missing."
)
READ_ONLY = " Read project files only. Do not edit files, run commands that change state, or access the network."


def array_suffix(questions):
    def encode(text):
        return (
            json.dumps(text, ensure_ascii=False)
            .replace("<", r"\u003c")
            .replace(">", r"\u003e")
            .replace("&", r"\u0026")
            .replace("\u2028", r"\u2028")
            .replace("\u2029", r"\u2029")
        )

    numbered = "".join(f"{i}. {encode(q)}\n" for i, q in enumerate(questions, 1))
    return (
        "Questions\n"
        + numbered
        + f"\nReturn only a JSON array of exactly {len(questions)} items in question order. "
        "Each item must be a string containing just the requested answer, or null when evidence is insufficient. "
        "No numbering, commentary or Markdown outside the answers.\n"
    )


def array_answers(text, count):
    try:
        values = json.loads(text)
    except (ValueError, RecursionError):
        return None
    if (
        not isinstance(values, list)
        or len(values) != count
        or any(
            v is not None and (not isinstance(v, str) or not v.strip()) for v in values
        )
    ):
        return None
    return values


def answers(text, count):
    rows = [line for line in text.splitlines() if line.strip()]
    if len(rows) != count:
        return [""] * count
    result = []
    for index, row in enumerate(rows, 1):
        match = re.fullmatch(rf"\s*{index}[.)]\s+(.+)", row)
        if not match:
            return [""] * count
        result.append(match[1])
    return result


def graded(check, answer):
    try:
        return bool(answer and check(answer))
    except (KeyError, SyntaxError, ValueError, ArithmeticError):
        return False


def trial(
    binary,
    group,
    enabled,
    live,
    diagnose,
    effort,
    suite,
    one_line,
    *,
    experiment=None,
    client_override=None,
    client_call=None,
):
    reader = experiment in ("reader", "array", "packet", "remaining")
    array = experiment is not None and experiment != "reader"
    packet = enabled and experiment in ("packet", "remaining")
    codex_guidance = experiment == "codex_guided"
    trace_branch = experiment in ("codex_trace", "codex_final")
    verify_edits = experiment == "codex_final"
    if packet and not (reader and array and enabled):
        raise ValueError("packets require prepared JSON reader questions")
    if array and one_line:
        raise ValueError("choose one answer format")
    tasks = (CHECKOUT if suite == "checkout" else GROUPS)[group]
    agent = (
        workflows.CLIENTS[group] if suite == "checkout" else workflows.client(tasks[0])
    )
    if reader:
        agent = "claude"
    if client_override is not None:
        agent = client_override
    with tempfile.TemporaryDirectory(prefix="ts-group-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        questions, checks = [], []
        if suite == "checkout":
            for task, check in checkout.prepare(root):
                questions.append(task + READ_ONLY)
                checks.append(check)
        for i in tasks if suite == "workflows" else ():
            fixture = Path(tmp) / str(i)
            fixture.mkdir()
            task, check, _ = sessions.task(fixture, i)
            for path in fixture.iterdir():
                target = root / path.name
                if target.exists():
                    raise ValueError("overlapping fixtures")
                target.write_bytes(path.read_bytes())
            questions.append(task + READ_ONLY)
            checks.append(check)
        suffix = (
            FORMAT + "\n" + "".join(f"{i}. {q}\n" for i, q in enumerate(questions, 1))
        )
        if one_line:
            suffix += (
                f"\nOutput contract: exactly {len(tasks)} lines in question order, each formatted as N. answer. "
                "Give only the requested values on each line. No headings, explanations, Markdown or extra labels. "
                "Resolve contradictions before replying. If an answer cannot be established, write UNRESOLVED on that line.\n"
            )
        if array:
            suffix = array_suffix(questions)
        prompt = suffix
        row = {
            "group": group,
            "suite": suite,
            "one_line": one_line,
            "effort": effort,
            "tasks": list(tasks),
            "agent": agent,
            "model": repairs.MODELS[agent],
            "fixture": repairs.digest(root),
            "enabled": enabled,
            "prepared": False,
        }
        start = time.monotonic()
        if enabled:
            args = [str(binary), "brief", "--auto", "--agent", agent]
            if array:
                args.append("--answers-json")
            if one_line:
                args.append("--one-line")
            for question in questions:
                args.extend(["--task", question])
            run = subprocess.run(
                args,
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
                capture_output=True,
                timeout=30,
                check=False,
            )
            if run.returncode == 0 and run.stdout.endswith("\n" + suffix):
                row["prepared"] = True
                prompt = run.stdout
                # Keep rejected guidance reproducible, outside the shipped CLI.
                if codex_guidance or trace_branch:
                    header, rest = prompt.split("\n", 1)
                    guidance = (
                        "Before replying, verify each answer against its own evidence. "
                        "Pair a condition with the result on that exact path."
                        if codex_guidance
                        else "For questions about conditional behavior, verify each input and output pair "
                        "by substituting that input and tracing the executed branch. Stop at the first return. "
                        "Distinguish the result for that input from the default for other inputs."
                    )
                    if codex_guidance or verify_edits:
                        guidance += " For proposed edits, vary each input and check the result against the requirement."
                    prompt = header + "\n" + guidance + "\n" + rest
        if verify_edits:
            row["verify_edits"] = True
        if trace_branch:
            row["trace_branch"] = True
        row["prompt_bytes"] = len(prompt.encode())
        if codex_guidance:
            row["codex_guidance"] = True
        if array:
            row["array"] = True
        if reader:
            row["reader"] = True
        if packet and row["prepared"]:
            row["packet"] = True
        if not live:
            return row
        result = (client_call or repairs.invoke)(
            agent,
            root,
            home,
            None,
            prompt,
            False,
            pipe=True,
            effort=effort,
            reader=reader,
            packet=packet and row["prepared"],
        )
        row["seconds"] = round(time.monotonic() - start, 2)
        answer = result.pop("answer")
        row.update(result)
        if array:
            parts = array_answers(answer, len(tasks))
            row["format_ok"] = parts is not None
            row["unresolved"] = parts.count(None) if parts is not None else None
            if parts is None:
                parts = [None] * len(tasks)
        else:
            parts = answers(answer, len(tasks))
            row["format_ok"] = any(parts)
        row["passed"] = [
            graded(check, part) for check, part in zip(checks, parts, strict=True)
        ]
        if diagnose:
            print(group, enabled, repr(answer[:500]), file=sys.stderr)
        return row


def compare(rows, suite="workflows"):
    groups = CHECKOUT if suite == "checkout" else GROUPS
    pairs = {}
    for r in rows:
        i, on = r["group"], r["enabled"]
        if (
            type(i) is not int
            or i not in range(len(groups))
            or r["effort"] not in ("low", "medium")
            or type(r.get("one_line", False)) is not bool
            or type(on) is not bool
            or (i, on) in pairs
            or r["tasks"] != list(groups[i])
            or r.get("suite", "workflows") != suite
            or r["agent"]
            != (
                workflows.CLIENTS[i]
                if suite == "checkout"
                else workflows.client(groups[i][0])
            )
            or r["model"] != repairs.MODELS[r["agent"]]
            or type(r["prepared"]) is not bool
            or (not on and r["prepared"])
            or len(r["passed"]) != len(groups[i])
            or any(type(v) is not bool for v in r["passed"])
            or any(
                type(r[k]) is not int or r[k] < 0
                for k in ("input", "output", "total", "cache_read")
            )
            or r["cache_read"] > r["input"]
            or not r["input"]
            or r["input"] + r["output"] != r["total"]
        ):
            raise ValueError("invalid or duplicate measurement")
        pairs[i, on] = r
    if len(pairs) != 2 * len(groups):
        raise ValueError("incomplete schedule")
    if (
        len(
            {
                (
                    r.get("one_line", False),
                    r.get("array", False),
                    r.get("reader", False),
                    r.get("packet", False),
                )
                for r in rows
            }
        )
        != 1
    ):
        raise ValueError("mixed response formats")
    for i in range(len(groups)):
        if (
            pairs[i, False]["effort"] != pairs[i, True]["effort"]
            or not pairs[i, False]["fixture"]
            or pairs[i, False]["fixture"] != pairs[i, True]["fixture"]
        ):
            raise ValueError("fixture mismatch")
    report = {}
    for client in ("all", *workflows.CLIENTS):
        selected = [
            i for i in range(len(groups)) if client in ("all", pairs[i, False]["agent"])
        ]
        a, b = [[pairs[i, on] for i in selected] for on in (False, True)]
        native, auto = [sum(r["total"] for r in arm) for arm in (a, b)]
        checks = [
            (x, y)
            for p, q in zip(a, b, strict=True)
            for x, y in zip(p["passed"], q["passed"], strict=True)
        ]
        report[client] = {
            "groups": len(selected),
            "prepared": sum(r["prepared"] for r in b),
            "questions": len(checks),
            "native": native,
            "auto": auto,
            "saved_percent": round(100 * (1 - auto / native), 2),
            "median_percent": round(
                100
                * median(
                    1 - q["total"] / p["total"] for p, q in zip(a, b, strict=True)
                ),
                2,
            ),
            "tools_native": sum(len(p["tools"]) for p in a),
            "tools_auto": sum(len(q["tools"]) for q in b),
            "correct_native": sum(x for x, y in checks),
            "correct_auto": sum(y for x, y in checks),
            "regressions": sum(x and not y for x, y in checks),
            "cheaper": sum(q["total"] < p["total"] for p, q in zip(a, b, strict=True)),
            "cheaper90": sum(
                10 * q["total"] <= p["total"] for p, q in zip(a, b, strict=True)
            ),
            "cheaper_all_correct": sum(
                q["prepared"] and q["total"] < p["total"] and all(q["passed"])
                for p, q in zip(a, b, strict=True)
            ),
        }
    return report


def recorded(stage):
    """Load whole rounds. Never select individual questions based on scores."""
    runs = json.loads(Path(__file__).with_suffix(".json").read_text())
    if stage in ("lines", "lines_checkout"):
        return runs[stage + "_codex"] + runs[stage + "_claude"]
    if stage == "checkout":
        return runs["check_codex"] + runs["check_claude"]
    baseline = "low" if stage in ("low", "verification") else "medium"
    rows = []
    for agent, source in (("codex", baseline), ("claude", "sonnet")):
        paired = runs[source]
        rows.extend(r for r in paired if not r["enabled"])
        if stage == "final":
            rows.extend(runs["test_" + agent])
        elif stage == "guard":
            rows.extend(runs[agent + "_guard"])
        elif agent == "codex" and stage in ("verification", "fresh"):
            rows.extend(runs[stage])
        else:
            rows.extend(r for r in paired if r["enabled"])
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--run", choices=workflows.CLIENTS)
    action.add_argument(
        "--recorded",
        choices=(
            "low",
            "verification",
            "medium",
            "fresh",
            "guard",
            "final",
            "checkout",
            "lines",
            "lines_checkout",
        ),
    )
    action.add_argument("--report", type=Path, nargs="+")
    parser.add_argument(
        "--suite", choices=("workflows", "checkout"), default="workflows"
    )
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument(
        "--prepared-only",
        action="store_true",
        help="repeat every prepared run for one client",
    )
    parser.add_argument("--effort", choices=("low", "medium"), default="low")
    parser.add_argument("--one-line", action="store_true")
    parser.add_argument("--diagnose", action="store_true")
    args = parser.parse_args()
    if args.recorded:
        suite = "checkout" if args.recorded.endswith("checkout") else "workflows"
        print(json.dumps(compare(recorded(args.recorded), suite), indent=2))
        return
    if args.report:
        rows = [
            json.loads(line)
            for path in args.report
            for line in path.read_text().splitlines()
        ]
        print(json.dumps(compare(rows, args.suite), indent=2))
        return
    for i, tasks in enumerate(CHECKOUT if args.suite == "checkout" else GROUPS):
        client = (
            workflows.CLIENTS[i]
            if args.suite == "checkout"
            else workflows.client(tasks[0])
        )
        if args.run and client != args.run:
            continue
        first = (i // 2 + i % 2) % 2 == 0
        for on in (
            (first, not first) if args.run and not args.prepared_only else (True,)
        ):
            print(
                json.dumps(
                    trial(
                        args.binary.resolve(),
                        i,
                        on,
                        bool(args.run),
                        args.diagnose,
                        args.effort,
                        args.suite,
                        args.one_line,
                    )
                ),
                flush=True,
            )


if __name__ == "__main__":
    main()
