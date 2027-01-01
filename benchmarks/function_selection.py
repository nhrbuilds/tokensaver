"""Compare local scoped edit previews with Go and Python ASTs. No model calls."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
from collections import Counter
from pathlib import Path

import pack_replay
import paired_files as pf
import tiktoken


def complete(prompt, pair, sources, spans):
    targets = re.split(r'^Target (\d+) "([^"]+)"\n', prompt, flags=re.MULTILINE)
    if len(targets) != 7:
        return False
    for i, (path, _) in enumerate(pair):
        n, name, body = targets[1 + 3 * i : 4 + 3 * i]
        if n != str(i + 1) or name != path:
            return False
        source = sources[path].split("\n")
        expected = sorted(
            (first, first + text.count("\n"))
            for _, symbol in pair
            for first, text in spans.get((path, symbol), ())
        )
        ranges = re.findall(r"^Lines (\d+)-(\d+)$", body, re.MULTILINE)
        if [(int(a), int(b)) for a, b in ranges] != expected:
            return False
        actual = re.findall(r"^([0-9]+)\|(.*)$", body, re.MULTILINE)
        if actual != [
            (str(line), source[line - 1])
            for a, b in expected
            for line in range(a, b + 1)
        ]:
            return False
    return True


def measure(binary, root, sources, spans, enc):
    def tokens(text):
        return len(enc.encode_ordinary(text))

    pairs = pf.sample(spans)
    sizes = {p: tokens(sources[p]) for pair in pairs for p, _ in pair}
    before, after, failed = [], [], Counter()
    env = {"HOME": str(root), "PATH": os.environ["PATH"], "TOKENSAVER_ANALYTICS": "off"}
    for pair in pairs:
        (p, a), (q, b) = pair
        task = f"Propose a change to {a} in {p} and {b} in {q}."
        full = sizes[p] + sizes[q] + tokens(task)
        result = subprocess.run(
            [
                binary,
                "ask",
                "codex",
                "--preview",
                "--task",
                task,
                "--edit",
                p,
                "--edit",
                q,
                "--within",
                a,
                "--within",
                b,
            ],
            capture_output=True,
            cwd=root,
            env=env,
            text=True,
            timeout=45,
            check=False,
        )
        reason = None
        cost = tokens(result.stdout)
        if result.returncode:
            if result.stdout:
                raise ValueError("partial preview")
            reason = next(
                (
                    r
                    for r in (
                        "sensitive",
                        "budget",
                        "boundary",
                        "overlapping",
                        "syntax",
                        "no selected",
                        "unsupported",
                    )
                    if r in result.stderr.lower()
                ),
                "other",
            )
            cost += tokens(result.stderr)
        elif not complete(result.stdout, pair, sources, spans):
            reason = "incomplete"
        if reason:
            cost += full
            failed[reason] += 1
        before.append(full)
        after.append(cost)
    corpus = [
        (p, n, hashlib.sha256(sources[p].encode()).hexdigest())
        for pair in pairs
        for p, n in pair
    ]
    return {
        "corpus": hashlib.sha256(json.dumps(corpus).encode()).hexdigest(),
        "pairs": len(pairs),
        "complete": len(pairs) - sum(failed.values()),
        "failures": dict(failed),
        **pack_replay.score(before, after),
    }


def run(binary):
    enc = tiktoken.get_encoding("o200k_base")
    result = {"revision": pf.src.REV, "python": sys.version.split()[0]}
    for lang, setup in (("go", pf.go_sources), ("python_stdlib", pf.python_sources)):
        with tempfile.TemporaryDirectory(prefix="ts-function-selection-") as tmp:
            root = Path(tmp)
            result[lang] = measure(binary, root, *setup(root), enc)
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    print(json.dumps(run(parser.parse_args().binary.resolve(strict=True)), indent=2))
