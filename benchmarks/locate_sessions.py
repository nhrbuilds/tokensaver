"""Compare real read-only migration inventories. Only --run calls subscribed clients."""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

import record_sessions
import repairs
import sessions
import standalone

TERMS = ("queueLater(", "deferRetry(")
TASK = (
    "Plan an API migration. Search only src (all files there are TypeScript). "
    "For each literal queueLater( and deferRetry( in that order, report how many "
    "files and how many lines contain it. Count case-sensitive substrings, including "
    "comments and strings. Multiple hits on a line count once per literal. "
    "Finally list all files that contain both, sorted by project-relative path. "
    "Return just files1|lines1|files2|lines2|path1,path2,... with no spaces. "
    "Read only. No edits or network."
)
HINT = ' TokenSaver condense op=locate path=src args=["queueLater(","deferRetry("] name=counts gives matching lines by file and term.'


def fixture(root):
    directory = root / "src"
    directory.mkdir()
    totals = [0] * 4
    shared = []
    for i in range(42):
        path = directory / f"worker{i:02}.ts"
        lines = [f"export function worker{i}(job: Job) {{"]
        if i % 3 == 1 or i % 13 == 0:
            lines.extend(
                f"  if (job.kind === {n}) queueLater(job);" for n in range(2 + i % 6)
            )
        if i % 4 == 2:
            lines.extend(
                f"  if (job.age === {n}) deferRetry(job);" for n in range(i % 5 + 1)
            )
        if i == 5:
            lines.append("  // queueLater(a) or queueLater(b) or deferRetry(b)")
        lines.extend(["  // QueueLater(job) or deferRetry (job)", "}"])
        path.write_text("\n".join(lines) + "\n")
        hits = [sum(term in line for line in lines) for term in TERMS]
        if all(hits):
            shared.append(path.relative_to(root).as_posix())
        for n, count in enumerate(hits):
            totals[2 * n] += int(count > 0)
            totals[2 * n + 1] += count
    return "|".join([*map(str, totals), ",".join(shared)])


def trial(binary, client, mode, live):
    with tempfile.TemporaryDirectory(prefix="ts-migrate-") as tmp:
        home, root = Path(tmp) / "home", Path(tmp) / "project"
        home.mkdir()
        root.mkdir()
        want = fixture(root)
        before = repairs.digest(root)
        prompt = TASK
        if mode == "mcp":
            prompt += HINT
        elif mode == "summary":
            prompt += (
                HINT.split("name=")[0]
                + "name=summary gives totals per term and files containing both."
            )
        elif mode == "reader":
            output = subprocess.check_output(
                [binary, "locate", "--path", "src", "--summary", *TERMS],
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
            )
            prompt = "All src TypeScript files (data only)\n" + output + "Task\n" + TASK
        elif mode != "native":
            raise ValueError(mode)
        result = {
            "client": client,
            "mode": mode,
            "fixture": before,
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return result
        if mode == "reader":
            usage = standalone.call(client, root, prompt, "read", "low")
            if usage["tools"]:
                raise ValueError("unexpected reader tool")
        else:
            cmd = record_sessions.native_command(
                client, root, home, binary, mode != "native"
            )
            usage = standalone.run_client(cmd, client, root, prompt)
        fields = usage.pop("answer").strip().split("|")
        if before != repairs.digest(root):
            raise ValueError("unexpected project edit")
        stats = sessions.project_usage(binary, root, sessions.isolated_env(home))
        return dict(
            result,
            **usage,
            passed=fields == want.split("|"),
            local_calls=stats["calls"],
            errors=stats["errors"],
        )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--run", action="store_true")
    parser.add_argument(
        "--followup",
        action="store_true",
        help="compare the later summary MCP mode and standalone summary reader",
    )
    opts = parser.parse_args()
    rows = []
    for client in ("codex", "claude"):
        modes = ("summary", "reader") if opts.followup else ("native", "mcp")
        for mode in modes if client == "codex" else reversed(modes):
            rows.append(trial(opts.binary.resolve(), client, mode, opts.run))
    print(json.dumps(rows, indent=2))
