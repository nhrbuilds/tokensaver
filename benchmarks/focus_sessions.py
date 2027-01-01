"""Two read-only tasks with native tools or the focus server. Only --run sends."""

import argparse
import json
import tempfile
from pathlib import Path

import record_sessions
import repairs
import sessions
import standalone

CLIENTS = ("claude", "codex")
CASES = ("config", "diagnosis")
HINT = " Use TokenSaver condense. For one small file use read with path. Otherwise use brief with the full question in task only."


def fixture(root, case):
    if case == "config":
        (root / "cache.ini").write_text("[cache]\nregion=east-3\nrefresh=17\nttl=421\n")
        return (
            "Read cache.ini. Give the cache region and TTL in that order. Return region|ttl with no spaces.",
            "east-3|421",
        )
    if case != "diagnosis":
        raise ValueError(case)
    rows = [f"PASS check dispatch option {k:04}" for k in range(1200)]
    rows[819] = (
        "FAILED exact_threshold plan=priority subtotal=3500 expected=0 actual=475"
    )
    (root / "shipping.log").write_text("\n".join(rows) + "\n")
    (root / "shipping.py").write_text(
        "def charge(subtotal, plan):\n"
        "    if subtotal > plan['minimum']:\n"
        "        return 0\n"
        "    return plan['fee']\n"
    )
    (root / "plans.json").write_text(
        json.dumps(
            {
                "standard": {"minimum": 2000, "fee": 200},
                "priority": {"minimum": 3500, "fee": 475},
            }
        )
    )
    (root / "delivery.md").write_text(
        "Shipping is free at or above the plan minimum. Below the minimum collect the plan fee.\n"
    )
    return (
        (
            "Diagnose the failure in shipping.log using shipping.py, plans.json and delivery.md. "
            "Give the failed case name, plan, required comparison operator for free shipping, "
            "and the correct fees at 3499, 3500 and 3501 for that plan. "
            "Return only case|plan|operator|fee1|fee2|fee3 with no spaces."
        ),
        "exact_threshold|priority|>=|475|0|0",
    )


def command(binary, client, root, home, focus):
    cmd = record_sessions.native_command(client, root, home, binary, focus)
    if not focus:
        return cmd
    if client == "claude":
        i = cmd.index("--mcp-config") + 1
        profile = json.loads(cmd[i])
        args = profile["mcpServers"]["tokensaver"]["args"]
        args[args.index("--inspect")] = "--focus"
        cmd[i] = json.dumps(profile)
        cmd[cmd.index("--tools") + 1] = ""
        cmd[cmd.index("--allowedTools") + 1] = "mcp__tokensaver__condense"
    else:
        i = next(
            i
            for i, arg in enumerate(cmd)
            if arg.startswith("mcp_servers.tokensaver.args=")
        )
        key, argv = cmd[i].split("=", 1)
        args = json.loads(argv)
        args[args.index("--inspect")] = "--focus"
        cmd[i] = key + "=" + json.dumps(args)
        cmd[-1:-1] = ["--disable", "shell_tool"]
    return cmd


def trial(binary, client, case, focus, live, *, guided=True):
    with tempfile.TemporaryDirectory(prefix="ts-focused-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        task, want = fixture(root, case)
        prompt = task + (HINT if focus and guided else "")
        before = repairs.digest(root)
        cmd = command(binary, client, root, home, focus)
        row = {
            "client": client,
            "task": case,
            "focus": focus,
            "fixture": before,
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        usage = standalone.run_client(cmd, client, root, prompt)
        answer = usage.pop("answer").strip()
        if before != repairs.digest(root):
            raise ValueError("unexpected project change")
        stats = sessions.project_usage(binary, root, sessions.isolated_env(home))
        return dict(
            row,
            **usage,
            passed=answer == want,
            local_calls=stats["calls"],
            errors=stats["errors"],
        )


def summarize(rows):
    pairs = {(r["client"], r["task"], r["focus"]): r for r in rows}
    expected = {(c, t, f) for c in CLIENTS for t in CASES for f in (False, True)}
    if len(rows) != len(expected) or pairs.keys() != expected:
        raise ValueError("expected one paired run per client and task")
    if any(
        r["input"] + r["output"] != r["total"]
        or r["total"] <= 0
        or not 0 <= r["cache_read"] <= r["input"]
        or not 0 <= r["errors"] <= r["local_calls"]
        for r in rows
    ):
        raise ValueError("invalid usage")
    native, focus = 0, 0
    complete = smaller = ninety = 0
    for client in CLIENTS:
        for case in CASES:
            before, after = (pairs[client, case, flag] for flag in (False, True))
            if (
                not before["fixture"]
                or before["fixture"] != after["fixture"]
                or before["local_calls"]
            ):
                raise ValueError("unmatched fixtures or contaminated baseline")
            native += before["total"]
            focus += after["total"]
            if after["passed"] and after["local_calls"] > after["errors"]:
                complete += 1
                smaller += after["total"] < before["total"]
                ninety += after["total"] * 10 <= before["total"]
    return {
        "native": native,
        "focus": focus,
        "reduction": round(100 * (1 - focus / native), 2),
        "native_passed": sum(r["passed"] for r in rows if not r["focus"]),
        "passed_with_mcp": complete,
        "passed_and_smaller": smaller,
        "passed_and_saved_90": ninety,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument(
        "--run",
        action="store_true",
        help="submit eight synthetic requests to the installed clients",
    )
    parser.add_argument(
        "--unguided", action="store_true", help="omit the tool hint in the focus arm"
    )
    opts = parser.parse_args()
    for n, case in enumerate(CASES):
        for i, client in enumerate(CLIENTS):
            for focus in (False, True) if (n + i) % 2 else (True, False):
                print(
                    json.dumps(
                        trial(
                            opts.binary.resolve(),
                            client,
                            case,
                            focus,
                            opts.run,
                            guided=not opts.unguided,
                        )
                    ),
                    flush=True,
                )
