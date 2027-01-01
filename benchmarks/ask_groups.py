"""Compare grouped questions in native clients and ask on a synthetic retry incident."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import grouped
import kiro_sessions
import repairs

questions = [
    "For attempt 3 with a base of 120 milliseconds, what does delay_ms in retry.py return? Integer only.",
    "What is retry.cap_ms in settings.json? Integer only.",
    "Which job first exhausted retries in worker.log? Give just the job ID.",
    "According to OPERATIONS.md which queue receives an exhausted job with status 503? Queue name only.",
]
expected = ["480", "750", "J-104", "backend-review"]
patterns = ["[0-9]+", "[0-9]+", "J-[0-9]+", "[a-z-]+"]
sources = {
    "retry.py": """def delay_ms(attempt, base):
    if attempt < 1:
        raise ValueError('attempt must be positive')
    return base * 2 ** (attempt - 1)
""",
    "settings.json": """{"network":{"cap_ms":900},"retry":{"base_ms":120,"cap_ms":750,"attempts":4}}
""",
    "worker.log": """10:01:00 INFO job=J-103 status=503 retry scheduled
10:01:01 WARN job=J-104 status=429 retry scheduled
10:01:02 INFO job=J-103 status=201 delivered
10:01:03 ERROR job=J-104 status=503 retries exhausted
10:01:04 ERROR job=J-102 status=400 invalid request
10:01:05 ERROR job=J-105 status=429 retries exhausted
""",
    "OPERATIONS.md": """# Failure handling

## Retry budget
Use the network ceiling for establishing connections only.
The retry ceiling limits waits between delivery attempts.

## Routing
On exhaustion, route HTTP 429 to quota-review and other 4xx responses
to request-review. Send status codes 500 through 599 to backend-review.
Keep the original job ID when rerouting.
""",
}

CLIENTS = ("claude", *kiro_sessions.MODELS)
PROMPT_SHA = "4aee979b538ee30eb07153645e488f63f1a178251a5f3b7f34e5efc6a9e9ac0d"


def run(binary, client, mode):
    if client not in CLIENTS or mode not in ("native", "ask", "preview"):
        raise ValueError("unsupported trial")
    with tempfile.TemporaryDirectory(prefix="ts-incident-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        for name, source in sources.items():
            (root / name).write_text(source)
        inputs = [x + grouped.READ_ONLY for x in questions]
        prompt = grouped.array_suffix(inputs)
        row = {"client": client, "mode": mode, "fixture": repairs.digest(root)}
        if mode == "native":
            if client == "claude":
                data = repairs.invoke(
                    "claude",
                    root,
                    home,
                    None,
                    prompt,
                    False,
                    pipe=True,
                    effort="low",
                    reader=True,
                )
                answer = data.pop("answer")
                row.update(
                    {k: data[k] for k in ("total", "cache_read", "input", "output")}
                )
            else:
                cfg = kiro_sessions.configuration(binary, root, home, "native")
                answer, data = kiro_sessions.invoke(client, "native", root, cfg, prompt)
                row["credits"] = data["credits"]
            row["calls"] = len(data["tools"])
        else:
            cmd = [binary, "ask", client, "--answers-json", "--tasks-stdin"]
            for pat in patterns:
                cmd.extend(["--expect", pat])

            def call(args):
                return subprocess.run(
                    [*cmd, *args],
                    check=False,
                    cwd=root,
                    input="\n".join(inputs) + "\n",
                    capture_output=True,
                    text=True,
                    timeout=330,
                    env={
                        **os.environ,
                        "TMPDIR": str(home),
                        "TOKENSAVER_ANALYTICS": "off",
                    },
                )

            result = call(["--preview"])
            draft = result.stdout
            if (
                result.returncode
                or not draft.endswith("\n" + prompt)
                or hashlib.sha256(draft.encode()).hexdigest() != PROMPT_SHA
            ):
                raise ValueError("changed retry incident preview")
            token = re.search("--send ([0-9a-f]{32})", result.stderr)[1]
            if mode == "preview":
                return dict(row, prompt_bytes=len(draft.encode()))
            result = call(["--send", token])
            row["status"] = result.returncode
            row["calls"] = 0 if result.returncode == 0 else None
            if client == "claude":
                m = re.search(
                    r"(\d+) tokens \((\d+) input including (\d+) cache reads, (\d+) output\)",
                    result.stderr,
                )
                if m:
                    row.update(
                        dict(
                            zip(
                                ("total", "input", "cache_read", "output"),
                                map(int, m.groups()),
                                strict=True,
                            )
                        )
                    )
            else:
                m = re.search(r"([0-9.]+) credits", result.stderr)
                if m:
                    row["credits"] = float(m[1])
            answer = result.stdout
        values = grouped.array_answers(answer, 4)
        row["passed"] = [
            a == b for a, b in zip(values or [None] * 4, expected, strict=True)
        ]
        return dict(row, format_ok=values is not None)


def summary(rows):
    cells = {(r["client"], r["mode"]): r for r in rows}
    if (
        len(rows) != 2 * len(CLIENTS)
        or set(cells) != {(c, m) for c in CLIENTS for m in ("ask", "native")}
        or len({r["fixture"] for r in rows}) != 1
    ):
        raise ValueError("missing or unmatched observations")
    result = {}
    for client in CLIENTS:
        unit = "total" if client == "claude" else "credits"
        a, b = cells[client, "native"], cells[client, "ask"]
        for r in (a, b):
            if (
                len(r["passed"]) != len(expected)
                or any(type(x) is not bool for x in r["passed"])
                or not r[unit] > 0
            ):
                raise ValueError("invalid grade or usage")
            if unit == "total" and (
                r["total"] != r["input"] + r["output"]
                or not 0 <= r["cache_read"] <= r["input"]
            ):
                raise ValueError("inconsistent token accounting")
        result[client] = {
            "unit": "tokens" if unit == "total" else unit,
            "saved_percent": round(100 * (1 - b[unit] / a[unit]), 2),
            "passed": [sum(r["passed"]) for r in (a, b)],
            "regressions": sum(
                before and not after
                for before, after in zip(a["passed"], b["passed"], strict=True)
            ),
        }
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--recorded", action="store_true")
    action.add_argument(
        "--run",
        choices=CLIENTS,
        help="spend quota on one native and one reviewed synthetic request",
    )
    args = parser.parse_args()
    if args.recorded:
        print(
            json.dumps(
                summary(
                    json.loads(Path(__file__).with_name("ask-groups.json").read_text())
                ),
                indent=2,
            )
        )
    else:
        binary = args.binary.resolve(strict=True)
        for client in CLIENTS:
            if args.run is None:
                print(json.dumps(run(binary, client, "preview")))
            elif client == args.run:
                for mode in (
                    ("ask", "native") if client == "kimi-k3" else ("native", "ask")
                ):
                    print(json.dumps(run(binary, client, mode)), flush=True)
