"""Offline paired evidence replay on the pinned Go sources from symbol_questions.

Adjacent distinct names in sorted order form disjoint pairs. Drop the last
name if unpaired. Each arm uses the same source root and default brief limits.
A refusal costs the question plus one full read of every file containing any
requested literal, using the oracle to avoid charging discovery. An incomplete
draft costs its own tokens plus that same fallback. The two singles are charged
independently, without assuming the second request can reuse the first.
"""

import argparse
import json
import os
import subprocess
import tempfile
from collections import defaultdict
from pathlib import Path

from cli_path import DEFAULT_BINARY
import symbol_questions as symbols
import tiktoken


def oracle(root, targets, enc):
    """Combine independent Go AST declaration spans with raw substring hits."""
    spans = defaultdict(list)
    expected = {}
    for (path, name), ranges in targets.items():
        spans[path].append((name, ranges))
        expected[name] = {}
    sizes = {}
    for file in sorted(root.rglob("*.go")):
        path = file.relative_to(root).as_posix()
        raw = file.read_bytes()
        source = raw.decode()
        sizes[path] = len(enc.encode_ordinary(source))
        lines = source.split("\n")
        for name, evidence in expected.items():
            if name in source:
                for number, line in enumerate(lines, 1):
                    if name in line:
                        evidence[path, number] = line
        for name, ranges in spans[path]:
            for start, end in ranges:
                first = raw.count(b"\n", 0, start) + 1
                last = raw.count(b"\n", 0, end - 1) + 1
                for number in range(first, last + 1):
                    expected[name][path, number] = lines[number - 1]
    return expected, sizes


def decode_evidence(draft):
    # Strip just the outer fence. Code can itself contain quote prefixes.
    for fence in ("`" * 3, "~~~"):
        prefix, found, block = draft.partition("\n" + fence + "\n")
        if found:
            if not prefix.endswith(")") or not block.endswith("\n" + fence + "\n"):
                raise ValueError("invalid source fence")
            body = block.removesuffix("\n" + fence + "\n")
            if fence in body:
                raise ValueError("ambiguous source fence")
            return symbols.evidence("\n".join("> " + line for line in body.split("\n")))
    return symbols.evidence(draft)


def request(binary, root, names, expected, sizes, enc):
    if len(names) == 1:
        question = f"Explain the implementation of `{names[0]}`."
    else:
        question = f"Compare the implementations of `{names[0]}` and `{names[1]}`."
    result = subprocess.run(
        [str(binary), "brief", "--auto", "--task", question],
        cwd=root,
        env={**os.environ, "TOKENSAVER_ANALYTICS": "off"},
        capture_output=True,
        text=True,
        timeout=30,
        check=False,
    )
    draft = result.stdout
    if result.returncode and draft:
        raise ValueError("partial draft on failed request")
    cost = len(enc.encode_ordinary(draft))
    if not result.returncode:
        suffix = "\nTask\n" + question + "\n"
        if not draft.endswith(suffix):
            raise ValueError("question changed")
        try:
            actual = decode_evidence(draft.removesuffix(suffix))
        except (IndexError, ValueError):
            actual = {}
        if expected.items() <= actual.items():
            return "complete", cost, 0
    files = {path for path, _ in expected}
    fallback = len(enc.encode_ordinary(question)) + sum(sizes[path] for path in files)
    return "refused" if result.returncode else "incomplete", cost, fallback


def measure(binary, root, targets, enc):
    expected, sizes = oracle(root, targets, enc)
    names = sorted(expected)
    if len(names) < 2:
        raise ValueError("need two distinct function names")
    pairs = list(zip(names[::2], names[1::2]))
    report = {
        "encoding": "o200k_base",
        "files": len(sizes),
        "names": len(names),
        "pairs": len(pairs),
        "unpaired": names[-1] if len(names) % 2 else None,
        "required_lines_separate": 0,
        "required_lines_union": 0,
        "pairs_sharing_lines": 0,
        "all_three_complete": 0,
        "singles_tokens_when_all_complete": 0,
        "paired_tokens_when_all_complete": 0,
        "paired_smaller_when_all_complete": 0,
    }
    for arm in ("singles", "paired"):
        report[arm] = {
            "complete": 0,
            "refused": 0,
            "incomplete": 0,
            "draft_tokens": 0,
            "fallback_tokens": 0,
            "total_tokens": 0,
        }
    for a, b in pairs:
        left, right = expected[a], expected[b]
        both = left | right
        report["required_lines_separate"] += len(left) + len(right)
        report["required_lines_union"] += len(both)
        report["pairs_sharing_lines"] += len(both) < len(left) + len(right)
        costs = []
        for names, evidence in [((a,), left), ((b,), right), ((a, b), both)]:
            arm = report["paired" if len(names) == 2 else "singles"]
            status, cost, fallback = request(binary, root, names, evidence, sizes, enc)
            arm[status] += 1
            arm["draft_tokens"] += cost
            arm["fallback_tokens"] += fallback
            arm["total_tokens"] += cost + fallback
            if status == "complete":
                costs.append(cost)
        if len(costs) == 3:
            separate = costs[0] + costs[1]
            report["all_three_complete"] += 1
            report["singles_tokens_when_all_complete"] += separate
            report["paired_tokens_when_all_complete"] += costs[2]
            report["paired_smaller_when_all_complete"] += costs[2] < separate
    report["shared_required_lines"] = (
        report["required_lines_separate"] - report["required_lines_union"]
    )
    report["tokens_saved_including_fallbacks"] = (
        report["singles"]["total_tokens"] - report["paired"]["total_tokens"]
    )
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--rev", default=symbols.src.REV)
    args = parser.parse_args()
    encoding = tiktoken.get_encoding("o200k_base")
    with tempfile.TemporaryDirectory(prefix="ts-multi-symbol-") as tmp:
        root = Path(tmp)
        symbols.src.materialize(root, args.rev)
        report = measure(
            args.binary.resolve(), root, symbols.src.queries(root), encoding
        )
        print(json.dumps({"revision": args.rev, **report}, indent=2))
