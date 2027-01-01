"""Check exact implementation coverage with no file hints. Local only."""

import argparse
import json
import os
import re
import subprocess
import tempfile
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import source_questions as src
import tiktoken


def evidence(draft):
    """Map both range blocks and old single-line references to file and line."""
    lines = [s[2:] for s in draft.split("\n") if s.startswith("> ")]
    found = {}
    i = 0
    path = None
    while i < len(lines):
        line = lines[i]
        i += 1
        block = re.fullmatch(r'"([^"]+)":(\d+)-(\d+)', line)
        if block:
            path = block[1]
            for n in range(int(block[2]), int(block[3]) + 1):
                found[path, n] = lines[i]
                i += 1
            continue
        ref = re.fullmatch(
            r'(?:"([^"]+)":|  )(\d+)(?: in "[^"]+"\[\d+-\d+\])?: (.*)', line
        )
        if ref and (ref[1] or path):
            path = ref[1] or path
            found[path, int(ref[2])] = ref[3]
            continue
        raise ValueError(f"unexpected reference: {line[:80]}")
    return found


def measure(binary, root, targets, enc):
    # Group every overload and receiver with the same name across packages.
    bodies = defaultdict(dict)
    for (path, name), spans in targets.items():
        raw = (root / path).read_bytes()
        lines = raw.decode().split("\n")
        for start, end in spans:
            first = raw[:start].count(b"\n")
            last = raw[:end].count(b"\n")
            for i in range(first, last + 1):
                bodies[name][path, i + 1] = lines[i]
    prepared = complete = 0
    sizes = []
    failures = Counter()
    for name, expected in sorted(bodies.items()):
        task = f"Explain the implementation of `{name}`."
        result = subprocess.run(
            [str(binary), "brief", "--auto", "--task", task],
            cwd=root,
            env={**os.environ, "TOKENSAVER_ANALYTICS": "off"},
            capture_output=True,
            check=False,
            text=True,
            timeout=30,
        )
        if result.returncode:
            if result.stdout:
                raise ValueError("partial draft")
            failures[result.stderr.strip()] += 1
            continue
        if not result.stdout.endswith("\nTask\n" + task + "\n"):
            raise ValueError("question changed")
        prepared += 1
        actual = evidence(result.stdout)
        if expected.items() <= actual.items():
            complete += 1
        sizes.append(len(enc.encode_ordinary(result.stdout)))
    return {
        "names": len(bodies),
        "declarations": sum(map(len, targets.values())),
        "prepared": prepared,
        "complete": complete,
        "failures": dict(failures),
        "median_prompt_tokens_prepared": median(sizes) if sizes else None,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--rev", default=src.REV)
    args = parser.parse_args()
    enc = tiktoken.get_encoding("o200k_base")
    with tempfile.TemporaryDirectory(prefix="ts-symbols-") as tmp:
        root = Path(tmp)
        src.materialize(root, args.rev)
        print(
            json.dumps(
                measure(args.binary.resolve(), root, src.queries(root), enc), indent=2
            )
        )


if __name__ == "__main__":
    main()
