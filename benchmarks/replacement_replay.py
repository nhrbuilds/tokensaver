"""Replay uniform literal substitutions against existing per-line proposals.

Measure serialized prompt and synthetic reply, excluding session overhead.
If a shortcut fails, charge the ordinary per-line attempt as well. Both
modes must independently reproduce the requested bytes on both hunk sides.
"""

import argparse
import json
import os
import re
import subprocess
import tempfile
from collections import Counter
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import line_replay as lines
import source_questions as src
import tiktoken


def measure(binary, root, files, limit=180, *, direct_only=False):
    enc = tiktoken.get_encoding("o200k_base")
    choices = lines.candidates(files)
    report = Counter()
    saves = []
    for word, targets in lines.sample(files, choices, limit or len(choices)):
        task = f"Replace every literal `{word}` with `{word}V2` in all targets, preserving everything else."
        evidence, edits = lines.selection(word, targets)
        costs = []
        for uniform in [False] if direct_only else [False, True]:
            options = ["--replace"] if uniform else []
            cost = 0

            def invoke(
                action, *flags, data="", options=options, word=word, targets=targets
            ):
                result = subprocess.run(
                    [
                        binary,
                        "patch",
                        action,
                        *options,
                        "--match",
                        word,
                        *flags,
                        *targets,
                    ],
                    cwd=root,
                    env={
                        "PATH": os.environ["PATH"],
                        "HOME": str(root),
                        "TOKENSAVER_ANALYTICS": "off",
                    },
                    input=data,
                    text=True,
                    capture_output=True,
                    timeout=30,
                    check=False,
                )
                if result.returncode and result.stdout:
                    raise ValueError("partial result on refusal")
                return None if result.returncode else result.stdout

            if not uniform:
                direct = invoke("replace", "--with", word + "V2")
                if direct:
                    lines.check_diff(direct, targets, word)
                report["direct_pass"] += bool(direct)
                if direct_only:
                    report["cases"] += 1
                    continue
            prompt = invoke("prompt", "--task", task)
            diff = None
            if prompt:
                if uniform:
                    base = re.search(r'\["([0-9a-f]{20})",', prompt)[1]
                    summary = "".join(
                        f"{p} [{text.count(word)}]\n" for p, text in targets.items()
                    )
                    if summary not in prompt or task not in prompt:
                        raise ValueError("wrong counts or task")
                    reply = json.dumps([base, [word, word + "V2"]])
                else:
                    base = lines.check_prompt(prompt, task, evidence)
                    reply = json.dumps([base, *edits])
                cost = len(enc.encode_ordinary(prompt)) + len(
                    enc.encode_ordinary(reply)
                )
                diff = invoke("diff", data=reply)
                if diff:
                    lines.check_diff(diff, targets, word)
            costs.append((bool(diff), cost))
        if direct_only:
            continue
        (prior_ok, prior), (now_ok, now) = costs
        report["cases"] += 1
        report["line_pass"] += prior_ok
        report["uniform_pass"] += now_ok
        if prior_ok:
            if not now_ok:
                now += prior
            report["line_tokens"] += prior
            report["uniform_tokens_with_fallback"] += now
            report["less"] += now < prior
            report["at_least_90"] += now * 10 <= prior
            saves.append(1 - now / prior)
        elif now_ok:
            report["newly_supported_tokens"] += now
        else:
            report["neither"] += 1
    if direct_only:
        return dict(report)
    return {
        **report,
        "median_percent": round(100 * median(saves), 2),
        "saved_percent": round(
            100 * (1 - report["uniform_tokens_with_fallback"] / report["line_tokens"]),
            2,
        ),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--direct-only", action="store_true")
    parser.add_argument("--all", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="ts-uniform-") as tmp:
        root = Path(tmp)
        src.materialize(root, src.REV)
        files = {
            p.relative_to(root).as_posix(): p.read_bytes().decode()
            for p in sorted(root.rglob("*.go"))
        }
        result = measure(
            args.binary.resolve(),
            root,
            files,
            None if args.all else 180,
            direct_only=args.direct_only,
        )
        print(
            json.dumps(
                {"revision": src.REV, "encoding": "o200k_base", **result}, indent=2
            )
        )
