"""Compare single-question CLI sessions on tiny runtime regressions and a config audit.

By default just execute the local Python/Node fixtures and verify the drafts.
--run consumes quota for ten isolated read-only CLI sessions.
"""

import argparse
import json
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import NamedTuple

from cli_path import DEFAULT_BINARY
import repairs
import sessions


class Failure(NamedTuple):
    language: str
    body: str
    broken: str
    fixed: str
    examples: tuple


FAILURES = {
    "capacity": Failure(
        "py",
        """def reserve(used, request, capacity):
    # Exact fits are valid reservations.
    remaining = capacity - used
    if request >= remaining:
        raise ValueError("quota exceeded")
    return remaining - request
""",
        "if request >= remaining:",
        "if request > remaining:",
        (("3, 2, 5", 0), ("0, 1, 2", 1), ("4, 2, 5", None)),
    ),
    "page": Failure(
        "js",
        """function reserve(page, size, total) {
  // One-based pages start at a zero-based offset.
  const offset = page * size;
  if (offset >= total) throw new RangeError("page past end");
  return offset;
}
module.exports = reserve;
""",
        "const offset = page * size;",
        "const offset = (page - 1) * size;",
        (("2, 4, 7", 4), ("1, 2, 2", 0), ("3, 4, 8", None)),
    ),
    "discount": Failure(
        "py",
        """def reserve(price, percent):
    # A discount can reduce the payable amount to zero.
    discount = price * percent // 10
    payable = price - discount
    if payable < 0:
        raise ArithmeticError("negative payable")
    return payable
""",
        "discount = price * percent // 10",
        "discount = price * percent // 100",
        (("1000, 25", 750), ("99, 100", 0), ("125, 0", 125)),
    ),
    "timeout": Failure(
        "js",
        """function reserve(seconds, maxMillis) {
  const millis = seconds * 10000;
  if (millis > maxMillis) throw new RangeError("delay over limit");
  return millis;
}
module.exports = reserve;
""",
        "const millis = seconds * 10000;",
        "const millis = seconds * 1000;",
        (("2, 2500", 2000), ("0.5, 500", 500), ("1, 900", None)),
    ),
}
SCHEDULE = (
    ("capacity", "codex", True),
    ("page", "claude", False),
    ("discount", "claude", True),
    ("timeout", "codex", False),
    ("settings", "claude", False),
)


def prepare(root, case):
    if case == "settings":
        return repairs.prepare(root, case)
    f = FAILURES[case]
    root.mkdir()
    path = root / ("policy." + f.language)
    entry = root / ("run." + f.language)

    def execute(args):
        if f.language == "py":
            entry.write_text(f"from policy import reserve\nprint(reserve({args}))\n")
            cmd = [sys.executable, "-B", entry.name]
        else:
            entry.write_text(
                f'const reserve = require("./policy");\nconsole.log(reserve({args}));\n'
            )
            cmd = ["node", entry.name]
        return subprocess.run(
            cmd, check=False, capture_output=True, text=True, cwd=root, timeout=10
        )

    # Only execute known fixture code. The model's response is compared as text.
    path.write_text(f.body.replace(f.broken, f.fixed))
    for args, expected in f.examples:
        result = execute(args)
        if expected is None:
            if result.returncode == 0 or path.name not in result.stderr:
                raise ValueError("invalid rejection case")
        elif result.returncode or result.stdout.strip() != str(expected):
            raise ValueError("reference repair failed")
    path.write_text(f.body)
    result = execute(f.examples[0][0])
    if not result.returncode or path.name not in result.stderr:
        raise ValueError("missing failure")
    (root / "run.log").write_text(result.stderr.replace(str(root) + "/", ""))
    task = (
        "Diagnose the failure in run.log. Repair the one-line regression in the calculation "
        "or comparison, keeping variable names, style and existing validation. "
        "Reply with exactly two lines of code, the wrong line then its replacement. No explanation."
    )
    return task, f.broken + "\n" + f.fixed


def grade(answer, expected):
    return [
        s.strip() for s in sessions.clean_answer(answer).splitlines()
    ] == expected.splitlines()


def trial(
    binary, fixture, case, task, expected, agent, enabled, live, *, client_call=None
):
    with tempfile.TemporaryDirectory(prefix="ts-diagnose-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        shutil.copytree(fixture, root)
        home.mkdir()
        task += " Read only project files. No network or edits."
        prompt = task
        if enabled:
            flags = [] if case == "settings" else ["--follow-locations"]
            prompt = subprocess.check_output(
                [
                    str(binary),
                    "brief",
                    "--auto",
                    "--agent",
                    agent,
                    *flags,
                    "--task",
                    task,
                ],
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
                timeout=20,
            )
            required = (
                expected.split()
                if case == "settings"
                else [FAILURES[case].broken, "reserve("]
            )
            if not prompt.endswith("\nTask\n" + task + "\n") or any(
                s not in prompt for s in required
            ):
                raise ValueError("incomplete draft")
        effort = "medium" if agent == "codex" else "low"
        row = {
            "case": case,
            "agent": agent,
            "model": repairs.MODELS[agent],
            "effort": effort,
            "enabled": enabled,
            "fixture": repairs.digest(root),
            "prompt_bytes": len(prompt.encode()),
        }
        if live:
            usage = (client_call or repairs.invoke)(
                agent, root, home, None, prompt, False, pipe=True, effort=effort
            )
            row["passed"] = grade(usage.pop("answer"), expected)
            row.update(usage)
            if repairs.digest(root) != row["fixture"]:
                raise ValueError("unexpected project change")
        return row


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--run", action="store_true")
    args = parser.parse_args()
    for case, agent, first in SCHEDULE:
        with tempfile.TemporaryDirectory(prefix="ts-runtime-") as tmp:
            fixture = Path(tmp) / "fixture"
            task, expected = prepare(fixture, case)
            for enabled in (first, not first) if args.run else (True,):
                row = trial(
                    args.binary.resolve(),
                    fixture,
                    case,
                    task,
                    expected,
                    agent,
                    enabled,
                    args.run,
                )
                print(json.dumps(row), flush=True)


if __name__ == "__main__":
    main()
