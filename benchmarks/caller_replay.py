"""File-specific caller questions. Local only. Includes the cost of failed drafts."""

import argparse
import ast
import hashlib
import json
import os
import re
import subprocess
import sys
import sysconfig
import tempfile
import tokenize
from collections import defaultdict
from pathlib import Path
from statistics import median

import source_questions as src
import tiktoken
from related_replay import named_complete


def python_spans(source):
    for node in ast.walk(ast.parse(source)):
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            start = min([node.lineno, *(d.lineno for d in node.decorator_list)])
            yield start, node.end_lineno


def go_spans(root):
    by_file = defaultdict(list)
    for (path, _), offsets in src.queries(root).items():
        data = (root / path).read_bytes()
        for a, b in offsets:
            by_file[path].append(
                (1 + data.count(b"\n", 0, a), 1 + data.count(b"\n", 0, b - 1))
            )
    return by_file


def candidates(source, spans):
    """Lexical call shapes inside named functions. Keep false positives too."""
    lines = source.split("\n")
    results = defaultdict(set)
    for a, b in spans:
        for line in lines[a - 1 : b]:
            for hit in re.finditer(r"\b([a-zA-Z_][a-zA-Z_0-9]{2,})\(", line):
                # Ignore declarations when building the pool, not during grading.
                if re.search(
                    r"\b(?:func(?:\s*\([^)]*\))?|def|class)\s+$", line[: hit.start()]
                ):
                    continue
                results[hit[1]].add((a, b))
    return results


def required(source, spans, name):
    """All literal hits and the innermost named function for each hit line."""
    lines = source.split("\n")
    blocks = []
    for n, line in enumerate(lines, 1):
        if name in line:
            a, b = min(
                ((a, b) for a, b in spans if a <= n <= b),
                key=lambda pair: pair[1] - pair[0],
                default=(n, n),
            )
            blocks.append((a, "\n".join(lines[a - 1 : b])))
    if not blocks:
        raise ValueError("missing target")
    return blocks


def sample(entries, limit=200):
    pool = sorted(
        (path, name)
        for path, (source, spans) in entries.items()
        for name in candidates(source, spans)
    )
    size = min(len(pool), limit)
    if not size:
        raise ValueError("no questions")
    return [pool[(2 * i + 1) * len(pool) // (2 * size)] for i in range(size)]


def measure(binary, root, entries, tokens):
    queries = sample(entries)
    whole = {path: tokens(entries[path][0]) for path, _ in queries}
    costs = []
    failed = defaultdict(int)
    env = {"PATH": os.environ["PATH"], "HOME": str(root), "TOKENSAVER_ANALYTICS": "off"}
    for path, name in queries:
        source, spans = entries[path]
        task = f"Which functions call `{name}` in {path}?"
        full = whole[path] + tokens(task)
        r = subprocess.run(
            [binary, "brief", "--auto", "--task", task],
            cwd=root,
            check=False,
            env=env,
            text=True,
            capture_output=True,
            timeout=30,
        )
        cost = tokens(r.stdout) + tokens(r.stderr)
        suffix = "\nTask\n" + task + "\n"
        if r.returncode:
            if r.stdout:
                raise ValueError("partial response")
            reason = next(
                (s for s in ("budget", "sensitive") if s in r.stderr.lower()), "other"
            )
        elif not r.stdout.endswith(suffix):
            raise ValueError("task changed")
        elif not named_complete(
            r.stdout.removesuffix(suffix), path, source, required(source, spans, name)
        ):
            reason = "incomplete"
        else:
            reason = ""
        if reason:
            failed[reason] += 1
            cost += full
        costs.append((cost, full))
    total = sum(a for a, b in costs)
    full = sum(b for a, b in costs)
    corpus = [
        (p, n, hashlib.sha256(entries[p][0].encode()).hexdigest()) for p, n in queries
    ]
    return {
        "corpus": hashlib.sha256(json.dumps(corpus).encode()).hexdigest(),
        "questions": len(costs),
        "complete": len(costs) - sum(failed.values()),
        "failures": dict(failed),
        "smaller": sum(a < b for a, b in costs),
        "at_least_90": sum(10 * a <= b for a, b in costs),
        "full": full,
        "returned": total,
        "saved_percent": round(100 * (1 - total / full), 2),
        "median_percent": round(100 * median(1 - a / b for a, b in costs), 2),
    }


def run(binary):
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(s):
        return len(enc.encode_ordinary(s))

    report = {"revision": src.REV, "python": sys.version.split()[0]}
    with tempfile.TemporaryDirectory(prefix="ts-callers-") as tmp:
        root = Path(tmp)
        src.materialize(root, src.REV)
        entries = {
            p: ((root / p).read_text(), spans) for p, spans in go_spans(root).items()
        }
        report["go"] = measure(binary, root, entries, tokens)
        entries = {}
        for path in sorted(Path(sysconfig.get_path("stdlib")).glob("*.py")):
            if path.is_symlink() or not path.is_file():
                continue
            with tokenize.open(path) as f:
                source = f.read()
            (root / path.name).write_text(source)
            entries[path.name] = (source, list(python_spans(source)))
        report["stdlib"] = measure(binary, root, entries, tokens)
    return report


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    args = p.parse_args()
    print(json.dumps(run(args.binary.resolve(strict=True)), indent=2))
