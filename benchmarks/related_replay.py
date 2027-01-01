"""Offline coverage of same-module Python helper declarations.

The unit is one public module-level function with at least one other
module-level function called by plain name. Each module is a separate root.
"""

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
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

import tiktoken

from cli_path import DEFAULT_BINARY
from measure import expand

ROOT = Path(__file__).resolve().parents[1]


def graph(source, *, with_lines=False):
    bodies = defaultdict(list)
    links = defaultdict(set)
    lines = source.split("\n")
    for node in ast.parse(source).body:
        if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            continue
        start = min([node.lineno] + [d.lineno for d in node.decorator_list])
        # AST offsets are UTF-8 bytes. Keep the source through the last
        # token. A trailing line comment can be outside the AST node.
        last = lines[node.end_lineno - 1].encode()[: node.end_col_offset].decode()
        body = "\n".join([*lines[start - 1 : node.end_lineno - 1], last])
        bodies[node.name].append((start, body) if with_lines else body)
        for sub in ast.walk(node):
            if isinstance(sub, ast.Call) and isinstance(sub.func, ast.Name):
                links[node.name].add(sub.func.id)
    for name in sorted(bodies):
        if name.startswith("_") or not (links[name] & bodies.keys()) - {name}:
            continue
        targets = {name}
        for _ in range(3):
            targets |= {
                dep for parent in targets for dep in links[parent] if dep in bodies
            }
        yield name, [s for n in sorted(targets) for s in bodies[n]]


def complete(draft, bodies):
    draft = draft.partition("\nAnswer each question independently in order.")[0]
    data = draft.rpartition("\nTask\n")[0] if "\nTask\n" in draft else draft
    evidence = "\n".join(line[2:] for line in data.split("\n") if line.startswith("> "))
    for marker in ("`" * 3, "~~~"):
        prefix, found, content = data.partition("\n" + marker + "\n")
        if (
            found
            and prefix.endswith("Read more if a needed fact is missing.")
            and content.endswith("\n" + marker + "\n")
        ):
            evidence = content.removesuffix("\n" + marker + "\n")
            break
    return all(evidence.count(body) >= count for body, count in Counter(bodies).items())


def named_complete(data, filename, source, bodies):
    """Check only the named file's evidence, with the task already removed."""
    _, found, section = data.partition(
        "\nFile " + json.dumps(filename, ensure_ascii=False)
    )
    # quoteEvidence prefixes even the empty part after a final LF.
    # When the task separator is removed this leaves a bare "> ".
    if (
        section.endswith("\n> ")
        and source.endswith("\n")
        and section.startswith(("\n> ", " (expand repeat markers before editing)\n> "))
    ):
        section = section.removesuffix("> ")
    if not found or not section.endswith("\n"):
        return False
    header, _, content = section[:-1].partition("\n")
    lines = source.removesuffix("\n").split("\n")
    if header in ("", " (expand repeat markers before editing)"):
        quoted = content.split("\n")
        if not all(line.startswith("> ") for line in quoted):
            return False
        evidence = [line[2:] for line in quoted]
        if header:
            try:
                evidence = list(expand("\n".join(evidence) + "\n"))
            except (ValueError, RuntimeError):
                return False
        if evidence != lines:
            return False
        covered = range(1, len(lines) + 1)
    else:
        # Read each block by its declared size. Source lines resembling
        # separators, labels or instructions are still ordinary Python data.
        covered = set()
        rows = iter(content.split("\n"))
        fence = None
        previous = 0
        for label in rows:
            if fence and label == fence:
                fence = None
                continue
            if not fence:
                fence = label[:3]
                if fence not in ("`" * 3, "~~~") or fence in source:
                    return False
                label = label[3:]
            elif label.startswith("@@"):
                if "@@L" in source:
                    return False
                label = label[2:]
            else:
                return False
            match = re.fullmatch(r"L([1-9][0-9]{0,7})-([1-9][0-9]{0,7})", label)
            if not match:
                return False
            first, last = map(int, match.groups())
            if not previous < first <= last <= len(lines):
                return False
            for number in range(first, last + 1):
                if next(rows, None) != lines[number - 1]:
                    return False
                covered.add(number)
            previous = last
        if fence:
            return False
    return all(
        all(number in covered for number in range(start, start + body.count("\n") + 1))
        for start, body in bodies
    )


def measure(binary, root, enc, queries, mode, filename, source):
    fallback = Counter()
    good = []
    savings = []
    cost = original = 0
    env = {"PATH": os.environ["PATH"], "HOME": str(root), "TOKENSAVER_ANALYTICS": "off"}
    for names, expected, whole in queries:
        if mode == "named":
            tasks = [
                f"Explain `{name}` and its helpers in {filename}." for name in names
            ]
        else:
            tasks = [f"Explain `{name}` and its helper functions." for name in names]
        opts = ["--related", names[0]] if mode == "related" else ["--auto"]
        if mode == "pairs":
            opts += ["--max-chars", "48000", "--max-lines", "1200"]
        for task in tasks:
            opts += ["--task", task]
        result = subprocess.run(
            [str(binary), "brief", *opts],
            cwd=root,
            env=env,
            text=True,
            capture_output=True,
            timeout=30,
            check=False,
        )
        questions = (
            tasks[0]
            if len(tasks) == 1
            else "\n".join(f"{i}. {q}" for i, q in enumerate(tasks, 1))
        )
        baseline = whole + len(enc.encode_ordinary(questions))
        original += baseline
        draft = result.stdout
        if result.returncode:
            if draft:
                raise ValueError("unexpected partial draft")
            err = result.stderr.lower()
            reason = next(
                (
                    flag
                    for flag in (
                        "budget",
                        "sensitive",
                        "syntax",
                        "parse",
                        "no matching",
                        "no literal",
                    )
                    if flag in err
                ),
                "other",
            )
            fallback[reason] += 1
            cost += baseline
            savings.append(0)
            continue
        suffix = "\nTask\n" if len(tasks) == 1 else "\n"
        if not draft.endswith(suffix + questions + "\n"):
            raise ValueError("question changed")
        n = len(enc.encode_ordinary(draft))
        cost += n
        if mode == "named":
            data = draft.removesuffix(suffix + questions + "\n")
            covered = named_complete(data, filename, source, expected[0])
        else:
            covered = all(
                complete(draft, [body for _, body in bodies]) for bodies in expected
            )
        if covered:
            good.append((n, baseline))
            savings.append(1 - n / baseline)
        else:
            fallback["missing expected code"] += 1
            cost += baseline
            savings.append(-n / baseline)
    return fallback, good, cost, original, savings


def run(binary, src, modes):
    enc = tiktoken.get_encoding("o200k_base")
    files = {}
    results = {mode: [] for mode in modes}
    for path in sorted(src.glob("*.py")):
        if path.is_symlink() or not path.is_file():
            continue
        with tokenize.open(path) as file:
            source = file.read()
        targets = list(graph(source, with_lines=True))
        if not targets:
            continue
        if len(targets) < 2 and modes == ["pairs"]:
            continue
        files[path.name] = hashlib.sha256(source.encode()).hexdigest()
        whole = len(enc.encode_ordinary(source))
        queries = [([name], [bodies], whole) for name, bodies in targets]
        if modes == ["pairs"]:
            queries = [
                ([a[0], b[0]], [a[1], b[1]], whole)
                for a, b in zip(targets[::2], targets[1::2])
            ]
        with tempfile.TemporaryDirectory(prefix="ts-helpers-") as tmp:
            root = Path(tmp)
            (root / path.name).write_text(source)
            for mode in modes:
                results[mode].append(
                    measure(binary, root, enc, queries, mode, path.name, source)
                )
    if not files:
        raise ValueError("empty source set")
    report = {
        "python": sys.version.split()[0],
        "modules": len(files),
        "corpus": hashlib.sha256(
            json.dumps(files, sort_keys=True).encode()
        ).hexdigest(),
    }
    for mode, items in results.items():
        misses = sum((r[0] for r in items), Counter())
        good = [pair for r in items for pair in r[1]]
        cost = sum(r[2] for r in items)
        base = sum(r[3] for r in items)
        report[mode] = {
            ("pairs" if mode == "pairs" else "questions"): len(good)
            + sum(misses.values()),
            "complete": len(good),
            "complete_and_smaller": sum(a < b for a, b in good),
            "at_least_90": sum(10 * a <= b for a, b in good),
            "fallbacks": dict(sorted(misses.items())),
            "full_file_tokens": base,
            "tokens_including_fallbacks": cost,
            "saved_percent": round(100 * (1 - cost / base), 2),
            "median_percent_including_fallbacks": round(
                100 * median(saving for r in items for saving in r[4]),
                2,
            ),
        }
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument(
        "--mode",
        choices=("auto", "related", "pairs", "named"),
        help=(
            "named asks --auto about a function in an explicit file. "
            "pairs groups adjacent alphabetical entries per module, discarding unpaired entries"
        ),
    )
    args = parser.parse_args()
    print(
        json.dumps(
            run(
                args.binary.resolve(),
                Path(sysconfig.get_path("stdlib")),
                [args.mode] if args.mode else ["auto", "related"],
            ),
            indent=2,
        )
    )
