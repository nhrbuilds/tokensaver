"""Two-file comparisons with lean native controls. Only --run spends quota."""

import argparse
import json
import os
import subprocess
import tempfile
from pathlib import Path

import repairs
import standalone

CASES = (
    (
        "codex",
        (
            (
                "enqueue_order",
                "queue.py",
                """def enqueue_order(order):
    if not accepted(order):
        return "pending"
    if order.get("archived"):
        return "closed"
    return send_packet(order)
""",
            ),
            (
                "release_order",
                "release.py",
                """def release_order(order):
    if not approved(order):
        return "locked"
    if order.get("archived"):
        return "hidden"
    return post_order(order)
""",
            ),
        ),
        "Give the first validation routine, the exact string on failure of that first validation, and the final call on success for each.",
        "accepted pending send_packet approved locked post_order",
    ),
    (
        "claude",
        (
            (
                "retryDelay",
                "client.ts",
                """export function retryDelay(status: number, attempt: number) {
  if (status === 429) return 955;
  if (attempt >= 4) return 0;
  return 85 * attempt;
}
""",
            ),
            (
                "queueDelay",
                "worker.ts",
                """export function queueDelay(status: number, attempt: number) {
  if (attempt >= 7) return 0;
  if (status === 503) return 850;
  return 95 * attempt;
}
""",
            ),
        ),
        "Give the special HTTP status, its literal delay, and the attempt cutoff for each.",
        "429 955 4 503 850 7",
    ),
)


def fixture(root, index):
    agent, entries, request, want = CASES[index]
    subjects = []
    for i, (name, path, block) in enumerate(entries):
        subjects.append(f"`{name}` in {path}")
        lines = []
        for j in range(180):
            if j == 57 + i * 64:
                lines.append(block)
            if path.endswith(".py"):
                lines.append(
                    f"def stage_{j}(item):\n    return item.get('stage{j}', {j * 13})\n"
                )
            else:
                lines.append(
                    f"export function stage{j}(count: number) {{ return count + {j * 13}; }}\n"
                )
        (root / path).write_text("\n".join(lines))
    task = (
        f"Compare {' and '.join(subjects)}. {request} "
        "Use function names without parentheses and strings without quotes. "
        "Return only six space-separated fields in the order requested, first function then second. "
        "No edits or network."
    )
    return agent, task, want


def trial(binary, index, prepared, live=False):
    with tempfile.TemporaryDirectory(prefix="ts-paired-live-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        agent, task, want = fixture(root, index)
        digest = repairs.digest(root)
        prompt = task
        if prepared:
            prompt = subprocess.check_output(
                [binary, "brief", "--auto", "--agent", agent, "--task", task],
                cwd=root,
                env={
                    "PATH": os.environ["PATH"],
                    "HOME": str(home),
                    "TOKENSAVER_ANALYTICS": "off",
                },
                text=True,
                timeout=20,
            )
            if not prompt.endswith("\nTask\n" + task + "\n") or any(
                block not in prompt for _, _, block in CASES[index][1]
            ):
                raise ValueError("incomplete comparison")
        row = {
            "case": index,
            "agent": agent,
            "model": repairs.MODELS[agent],
            "effort": "low",
            "fixture": digest,
            "prepared": prepared,
            "prompt_bytes": len(prompt.encode()),
        }
        if live:
            if prepared:
                result = standalone.call(agent, root, prompt, "read", "low")
            else:
                cmd = standalone.native_command(agent, home, standalone.NATIVE_RULES)
                result = standalone.run_client(cmd, agent, root, prompt)
            row.update(passed=result.pop("answer").strip() == want, **result)
        if repairs.digest(root) != digest:
            raise ValueError("project changed")
        return row


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--run", choices=["codex", "claude"])
    args = p.parse_args()
    for index, (client, *_) in enumerate(CASES):
        if args.run and args.run != client:
            continue
        for prepared in (index == 1, index == 0):
            print(
                json.dumps(
                    trial(
                        args.binary.resolve(strict=True),
                        index,
                        prepared,
                        bool(args.run),
                    )
                ),
                flush=True,
            )
