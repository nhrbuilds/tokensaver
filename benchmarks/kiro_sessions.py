"""Kiro V3 study. Only --run spends Kiro credits. No client settings are installed."""

import argparse
import json
import math
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import grouped
import repairs
import sessions

MODELS = ("kimi-k3", "grok-4.7")
TASKS = (0, 16)
MODES = ("native", "mcp", "brief", "reader")
NAME = "ts-study"
GUIDANCE = " When useful, prefer tokensaver condense with op brief and task set to the question including file names. Native reads are fine."
READ_ONLY = " Read project files only. Do not edit files, run commands that change state, or access the network."


def events(lines, model):
    active = {}
    tools = []
    endings = []
    metrics = []
    engines = []
    for line in lines:
        if not line.strip():
            continue
        item = json.loads(line)
        kind = item["type"]
        data = item.get("data", {})
        if kind == "runStarted":
            engines.append(data.get("engine"))
        if kind == "sessionUpdate":
            update = data["update"]
            for c in update.get("configOptions", []):
                if c["id"] in ("model", "mode"):
                    active[c["id"]] = c.get("currentValue")
            if update.get("sessionUpdate") == "tool_call":
                tag = update.get("_meta", {}).get("kiro", {}).get("serverName")
                tools.append(
                    "tokensaver"
                    if tag == "tokensaver"
                    else "load"
                    if update.get("title") == "Tool Load"
                    else "other"
                )
        if kind == "metadata" and "meteringUsage" in data:
            metrics.append(data)
        if kind == "runFinished":
            endings.append(data)
    if engines != ["v3"] or active != {"mode": NAME, "model": model}:
        raise ValueError("unexpected engine, agent or model")
    if len(endings) != 1 or len(metrics) != 1:
        raise ValueError("missing or ambiguous completion")
    end, meta = endings[0], metrics[0]
    if (
        not end.get("sessionId")
        or end["sessionId"] != meta.get("sessionId")
        or end.get("status") != "success"
        or end.get("stopReason") != "end_turn"
        or end.get("finalTextTruncated") is not False
        or not isinstance(end.get("finalText"), str)
    ):
        raise ValueError("incomplete Kiro turn")
    usage = meta["meteringUsage"]
    if len(usage) != 1 or usage[0].get("unit") != "credit":
        raise ValueError("missing Kiro credit accounting")
    result = {
        "tools": tools,
        "credits": usage[0]["value"],
        "context_percent": meta["contextUsagePercentage"],
        "turn_ms": meta["turnDurationMs"],
    }
    check_usage(result)
    return end["finalText"], result


def check_usage(r):
    if (
        any(
            type(r[k]) not in (int, float) or not math.isfinite(r[k]) or r[k] < 0
            for k in ("credits", "context_percent", "turn_ms")
        )
        or r["context_percent"] > 100
        or type(r["tools"]) is not list
        or any(t not in ("tokensaver", "load", "other") for t in r["tools"])
    ):
        raise ValueError("invalid Kiro usage")


def configuration(binary, root, home, mode):
    agent = {
        "name": NAME,
        "description": "Temporary read-only project inspection",
        "tools": ["read"],
        "includeMcpJson": False,
        "includePowers": False,
        "resources": [],
        "mcpServers": {},
    }
    if mode == "reader":
        profile = json.loads(
            subprocess.check_output(
                [binary, "config", "kiro", "--reader"],
                cwd=root,
                env=sessions.isolated_env(home),
            )
        )
        if (
            profile["tools"]
            or profile["mcpServers"]
            or profile["includeMcpJson"]
            or profile["includePowers"]
            or profile["resources"]
        ):
            raise ValueError("reader must have no configured tools or resources")
        agent["tools"] = profile["tools"]
        agent["prompt"] = profile["prompt"]
    if mode == "mcp":
        spec = json.loads(
            subprocess.check_output(
                [binary, "config", "kiro", "--stdio", "--root", root],
                cwd=root,
                env=sessions.isolated_env(home),
            )
        )["mcpServers"]["tokensaver"]
        if spec["command"] != str(binary) or spec["args"] != [
            "serve",
            "--root",
            str(root),
            "--no-cache",
            "--inspect",
        ]:
            raise ValueError("unexpected MCP configuration")
        spec["env"] = {"HOME": str(home), "TOKENSAVER_ANALYTICS": "on"}
        agent["tools"].append("@tokensaver/condense")
        agent["mcpServers"]["tokensaver"] = spec
    path = root / ".kiro" / "agents" / (NAME + ".json")
    path.parent.mkdir(parents=True)
    path.write_text(json.dumps(agent))
    return path


def invoke(model, mode, root, config, prompt, *, run_chat=subprocess.run):
    subprocess.run(
        ["kiro-cli", "agent", "validate", "--path", config],
        cwd=root,
        check=True,
        capture_output=True,
        timeout=30,
    )
    before = repairs.digest(root)
    trust = "fs_read,grep,glob" + (",@tokensaver/condense" if mode == "mcp" else "")
    if mode == "reader":
        trust = ""
    cmd = [
        "kiro-cli",
        "chat",
        "--agent-engine",
        "v3",
        "--agent",
        NAME,
        "--model",
        model,
        "--no-interactive",
        "--output-format",
        "stream-json",
        "--require-mcp-startup",
        "--trust-tools=" + trust,
        prompt,
    ]
    p = run_chat(
        cmd,
        cwd=root,
        stdin=subprocess.DEVNULL,
        text=True,
        capture_output=True,
        timeout=300,
        check=False,
    )
    if p.returncode:
        raise RuntimeError(f"Kiro exit {p.returncode} in {mode}")
    answer, usage = events(p.stdout.splitlines(), model)
    if repairs.digest(root) != before:
        raise ValueError("unexpected project change")
    return answer, usage


GROUP = (0, 4, 8, 10, 12, 14, 16, 18)


def group_fixture(root):
    tasks, grades = [], []
    for i in GROUP:
        verify = root.parent / str(i)
        verify.mkdir()
        task, grade, _ = sessions.task(verify, i)
        tasks.append(task + READ_ONLY)
        grades.append(grade)
        for path in verify.iterdir():
            target = root / path.name
            if target.exists():
                raise ValueError("overlapping source")
            target.write_bytes(path.read_bytes())
    return tasks, grades


def group_trial(binary, model, mode, live):
    if model not in MODELS or mode not in ("native", "reader"):
        raise ValueError("unknown group")
    with tempfile.TemporaryDirectory(prefix="ts-kiro-group-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        tasks, grades = group_fixture(root)
        prompt = grouped.array_suffix(tasks)
        if mode == "reader":
            cmd = [binary, "brief", "--auto", "--agent", "kiro", "--answers-json"]
            for q in tasks:
                cmd.extend(["--task", q])
            draft = subprocess.check_output(
                cmd, cwd=root, env=sessions.isolated_env(home), text=True
            )
            if not draft.endswith("\n" + prompt):
                raise ValueError("changed task")
            prompt = draft
        row = {
            "model": model,
            "mode": mode,
            "tasks": list(GROUP),
            "fixture": repairs.digest(root),
            "prompt_bytes": len(prompt.encode()),
        }
        config = configuration(binary, root, home, mode)
        if not live:
            return row
        try:
            answer, usage = invoke(model, mode, root, config, prompt)
        except subprocess.TimeoutExpired as exc:
            if exc.cmd[:2] != ["kiro-cli", "chat"]:
                raise
            return dict(row, timeouts_seconds=[exc.timeout])
        parts = grouped.array_answers(answer, len(tasks))
        row["format_ok"] = parts is not None
        row["passed"] = [
            grouped.graded(g, v)
            for g, v in zip(grades, parts or [None] * len(tasks), strict=True)
        ]
        return {**row, **usage}


def trial(binary, model, i, mode, live):
    if model not in MODELS or i not in TASKS or mode not in MODES:
        raise ValueError("unknown comparison")
    with tempfile.TemporaryDirectory(prefix="ts-kiro-run-") as tmp:
        root, home, verify = (Path(tmp) / name for name in ("project", "home", "check"))
        for p in (root, home, verify):
            p.mkdir()
        task, _, _ = sessions.task(root, i)
        _, grade, _ = sessions.task(verify, i)
        fixture = repairs.digest(root)
        if repairs.digest(verify) != fixture:
            raise ValueError("fixture mismatch")
        prompt = task + READ_ONLY
        if mode == "mcp":
            prompt += GUIDANCE
        if mode in ("brief", "reader"):
            draft = subprocess.check_output(
                [binary, "brief", "--auto", "--agent", "kiro", "--task", prompt],
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
            )
            if not draft.endswith("\nTask\n" + prompt + "\n"):
                raise ValueError("incomplete prepared prompt")
            prompt = draft
        config = configuration(binary, root, home, mode)
        row = {
            "model": model,
            "task": i,
            "mode": mode,
            "fixture": fixture,
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        answer, usage = invoke(model, mode, root, config, prompt)
        stats = sessions.project_usage(binary, root, sessions.isolated_env(home))
        try:
            passed = bool(grade(answer))
        except (KeyError, SyntaxError, ValueError, ArithmeticError):
            passed = False
        return dict(
            row,
            **usage,
            passed=passed,
            local_calls=stats["calls"],
            errors=stats["errors"],
            source_bytes=stats["original_bytes"],
            returned_bytes=stats["returned_bytes"],
        )


def schedule(model):
    for index, i in enumerate(TASKS):
        order = MODES[:3] if index == 0 else ("brief", "native", "mcp")
        for mode in order if model == MODELS[0] else reversed(order):
            yield i, mode
    for i in TASKS:
        yield i, "reader"


def recorded():
    return json.loads(Path(__file__).with_suffix(".json").read_text())


def report(rows):
    expected = {(model, i, mode) for model in MODELS for i in TASKS for mode in MODES}
    fixtures = {}
    for i in TASKS:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            sessions.task(root, i)
            fixtures[i] = repairs.digest(root)
    draft_sizes = {}
    for r in rows:
        key = (r["model"], r["task"], r["mode"])
        if key not in expected or type(r["task"]) is not int:
            raise ValueError("unexpected or duplicate Kiro run")
        expected.remove(key)
        check_usage(r)
        if (
            r["fixture"] != fixtures[r["task"]]
            or type(r["passed"]) is not bool
            or any(
                type(r[k]) is not int or r[k] < 0
                for k in (
                    "prompt_bytes",
                    "local_calls",
                    "errors",
                    "source_bytes",
                    "returned_bytes",
                )
            )
            or not r["prompt_bytes"]
            or r["errors"] > r["local_calls"]
        ):
            raise ValueError("mismatched fixture or measurements")
        if r["mode"] in ("reader", "brief"):
            if (
                r["local_calls"] != 1
                or r["errors"]
                or r["returned_bytes"] != r["prompt_bytes"]
                or draft_sizes.setdefault(r["task"], r["prompt_bytes"])
                != r["prompt_bytes"]
            ):
                raise ValueError("invalid prepared prompt")
        elif r["mode"] == "mcp":
            if r["local_calls"] != r["tools"].count("tokensaver"):
                raise ValueError("MCP usage mismatch")
        elif r["local_calls"]:
            raise ValueError("unexpected local call in native control")
        if r["mode"] != "mcp" and "tokensaver" in r["tools"]:
            raise ValueError("unexpected MCP call")
    if expected:
        raise ValueError("incomplete Kiro comparison")
    result = {}
    for model in MODELS:
        groups = {
            m: [r for r in rows if r["model"] == model and r["mode"] == m]
            for m in MODES
        }
        baseline = sum(r["credits"] for r in groups["native"])
        result[model] = {}
        for mode, group in groups.items():
            cost = sum(r["credits"] for r in group)
            result[model][mode] = {
                "credits": round(cost, 5),
                "credit_savings_percent": round(100 * (1 - cost / baseline), 2)
                if baseline
                else None,
                "passed": sum(r["passed"] for r in group),
                "mean_final_context_percent": round(
                    sum(r["context_percent"] for r in group) / len(group), 4
                ),
                "tool_calls": sum(len(r["tools"]) for r in group),
                "mcp_calls": sum(r["tools"].count("tokensaver") for r in group),
                "errors": sum(r["errors"] for r in group),
                "source_bytes": sum(r["source_bytes"] for r in group),
                "returned_bytes": sum(r["returned_bytes"] for r in group),
            }
    return result


def recorded_groups():
    return json.loads(Path(__file__).with_name("kiro-groups.json").read_text())


def group_report(rows):
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp) / "project"
        root.mkdir()
        group_fixture(root)
        fixture = repairs.digest(root)
    expected = {(model, mode) for model in MODELS for mode in ("native", "reader")}
    indexed = {}
    sizes = {}
    for r in rows:
        key = (r["model"], r["mode"])
        if key not in expected:
            raise ValueError("unexpected or duplicate Kiro group")
        expected.remove(key)
        timeouts = r.get("timeouts_seconds", [])
        if (
            r["tasks"] != list(GROUP)
            or any(type(i) is not int for i in r["tasks"])
            or r["fixture"] != fixture
            or type(r["prompt_bytes"]) is not int
            or r["prompt_bytes"] <= 0
            or sizes.setdefault(r["mode"], r["prompt_bytes"]) != r["prompt_bytes"]
            or type(timeouts) is not list
            or any(type(t) is not int or t <= 0 for t in timeouts)
        ):
            raise ValueError("mismatched Kiro group")
        if "credits" in r:
            check_usage(r)
            if (
                type(r["passed"]) is not list
                or len(r["passed"]) != len(GROUP)
                or any(type(x) is not bool for x in r["passed"])
                or type(r["format_ok"]) is not bool
                or (not r["format_ok"] and any(r["passed"]))
                or "tokensaver" in r["tools"]
            ):
                raise ValueError("invalid group measurements")
        elif not timeouts or set(r) != {
            "model",
            "mode",
            "tasks",
            "fixture",
            "prompt_bytes",
            "timeouts_seconds",
        }:
            raise ValueError("incomplete group measurements")
        indexed[key] = r
    if expected:
        raise ValueError("incomplete grouped comparison")
    result = {}
    for model in MODELS:
        native, reader = (indexed[model, m] for m in ("native", "reader"))
        stats = {}
        for r in (native, reader):
            entry = {
                "prompt_bytes": r["prompt_bytes"],
                "timeouts_seconds": r.get("timeouts_seconds", []),
            }
            if "credits" in r:
                entry.update(
                    credits=round(r["credits"], 5),
                    format_ok=r["format_ok"],
                    passed=sum(r["passed"]),
                    tool_calls=len(r["tools"]),
                )
            stats[r["mode"]] = entry
        baseline = native.get("credits")
        stats["credit_savings_percent"] = (
            round(100 * (1 - reader["credits"] / baseline), 2)
            if baseline and "credits" in reader
            else None
        )
        stats["regressions"] = (
            [
                i
                for i, before, after in zip(
                    GROUP, native["passed"], reader["passed"], strict=True
                )
                if before and not after
            ]
            if "passed" in native and "passed" in reader
            else None
        )
        result[model] = stats
    return result


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    action = p.add_mutually_exclusive_group()
    action.add_argument("--run", choices=MODELS)
    action.add_argument("--recorded", action="store_true")
    p.add_argument("--task", type=int, choices=TASKS)
    p.add_argument("--mode", choices=MODES)
    p.add_argument(
        "--group",
        action="store_true",
        help="eight questions together, native and reader",
    )
    args = p.parse_args()
    if args.group and (args.task is not None or args.mode):
        p.error("choose --group without individual task options")
    if args.recorded:
        if args.mode or args.task is not None:
            p.error("--recorded requires the full sample")
        result = group_report(recorded_groups()) if args.group else report(recorded())
        print(json.dumps(result, indent=2))
        return
    binary = args.binary.resolve(strict=True)
    for model in (args.run,) if args.run else MODELS:
        if args.group:
            for mode in (
                ("native", "reader") if model == MODELS[0] else ("reader", "native")
            ):
                print(
                    json.dumps(group_trial(binary, model, mode, bool(args.run))),
                    flush=True,
                )
            continue
        for i, mode in schedule(model):
            if (args.task is not None and args.task != i) or (
                args.mode and args.mode != mode
            ):
                continue
            print(json.dumps(trial(binary, model, i, mode, bool(args.run))), flush=True)


if __name__ == "__main__":
    main()
