"""The quality tasks on Codex Luna, native and guided focus. Only --run sends."""

import argparse
import hashlib
import json
import tempfile
from pathlib import Path

import focus_sessions
import opencode_quality as quality
import repairs
import standalone


def trial(binary, i, focus):
    with tempfile.TemporaryDirectory(prefix="ts-quality-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        question, want = quality.task(root, i)
        prompt = question + (focus_sessions.HINT if focus else "")
        before = repairs.digest(root)
        command = focus_sessions.command(binary, "codex", root, home, focus)
        usage = standalone.run_client(command, "codex", root, prompt)
        answer = usage.pop("answer").strip()
        if before != repairs.digest(root):
            raise ValueError("unexpected project change")
        return dict(
            usage,
            task=i,
            family=quality.CATEGORIES[i],
            focus=focus,
            answer=answer[:2000],
            passed=quality.correct(answer, want),
            format_ok=answer == want,
        )


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("--run", action="store_true")
    p.add_argument("--output", type=Path, required=True)
    opts = p.parse_args()
    if not opts.run:
        return p.print_help()
    binary = opts.binary.resolve(strict=True)
    digest = hashlib.sha256(binary.read_bytes()).hexdigest()
    rows = []
    for i in quality.TASKS:
        for focus in (False, True) if i % 2 else (True, False):
            rows.append(trial(binary, i, focus))
            opts.output.write_text(
                json.dumps({"binary_sha256": digest, "rows": rows}, indent=2) + "\n"
            )
            r = rows[-1]
            print(i, focus, r["passed"], r["total"], repr(r["answer"][:80]), flush=True)


if __name__ == "__main__":
    main()
