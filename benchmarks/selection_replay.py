"""Offline same-file searches plus range reads, checked against Go's AST."""

import argparse
import itertools
import json
import os
import shlex
import subprocess
import tempfile
from collections import Counter, defaultdict
from contextlib import closing
from pathlib import Path
from statistics import median

import scope_replay
import source_questions as src
import tiktoken
import view_replay


def cases(targets):
    """Pair consecutive distinct names in declaration order in each source file."""
    grouped = defaultdict(list)
    for (path, name), spans in targets.items():
        grouped[path].append((min(spans)[0], name))
    for path, entries in sorted(grouped.items()):
        names = [name for start, name in sorted(entries)]
        for first, second in itertools.pairwise(names):
            yield path, [first, second]


def expected(path, names, index, text):
    """Literal hits include calls, comments and strings as well as declarations."""
    required = set()
    for name in names:
        required.update(scope_replay.oracle({path: index}, name)[2])
    # Include the package header (or its leading comments) in the same request.
    required.update((path, i) for i in range(1, 4))
    blocks = list(scope_replay.blocks({path: text.splitlines(keepends=True)}, required))
    result = json.dumps(path) + "\n"
    for _, first, last, body in blocks:
        marker = "" if body.endswith("\n") else " (no final LF)"
        result += f"L{first}-{last}{marker}\n" + body.removesuffix("\n") + "\n"
    return result, blocks


def costs(before, after):
    if not before or len(before) != len(after) or min(before) <= 0:
        raise ValueError("missing comparison")
    rates = [1 - b / a for a, b in zip(before, after, strict=True)]
    return {
        "original": sum(before),
        "returned": sum(after),
        "reduction_percent": round(100 * (1 - sum(after) / sum(before)), 2),
        "median_percent": round(100 * median(rates), 2),
        "smaller": sum(s > 0 for s in rates),
        "saved_90": sum(s >= 0.9 for s in rates),
    }


def replay(binary, root, home, files, targets):
    index = scope_replay.index(files, targets)
    enc = tiktoken.get_encoding("o200k_base")

    def size(s):
        return len(enc.encode_ordinary(s))

    stats = Counter()
    counts = defaultdict(list)
    failures = []

    def shell(argv):
        return subprocess.check_output(
            argv,
            cwd=root,
            timeout=10,
            env={"PATH": os.environ["PATH"], "HOME": str(home), "LC_ALL": "C"},
        ).decode()

    with closing(view_replay.MCPServer(binary, root, home)) as server:
        for path, names in cases(targets):
            text = files[path]
            oracle, ranges = expected(path, names, index[path], text)
            search = [
                "rg",
                "--no-config",
                "-n",
                "-F",
                "-e",
                names[0],
                "-e",
                names[1],
                "--",
                path,
            ]
            hits = shell(search)
            lines = {int(line.partition(":")[0]) for line in hits.splitlines()}
            wanted = {
                i
                for i, line in enumerate(text.splitlines(), 1)
                if any(n in line for n in names)
            }
            if lines != wanted:
                raise ValueError("search lost a match")
            command = [
                "sed",
                "-n",
                ";".join(f"{first},{last}p" for _, first, last, _ in ranges),
                path,
            ]
            snippets = shell(command)
            if snippets != "".join(block[-1] for block in ranges):
                raise ValueError("invalid sed selection")
            args = {
                "op": "select",
                "path": path,
                "args": names,
                "source": True,
                "start_line": 1,
                "end_line": 3,
                "since": "page",
            }
            selected = 0
            parts = []
            while True:
                response = server.request(
                    "tools/call", {"name": "condense", "arguments": args}
                )
                failed = response["result"].get("isError", False)
                if failed:
                    answer = response["result"]["content"][0]["text"]
                    if "budget" not in answer:
                        raise ValueError(answer)
                else:
                    answer = view_replay.response_text(response)
                stats["calls"] += 1
                selected += sum(view_replay.token_counts(args, answer, enc).values())
                if failed:
                    stats["refused"] += 1
                    failures.append([path, *names])
                    break
                head, _, page = answer.partition("\n")
                if head.startswith("page:"):
                    if not page or len(parts) > 100:
                        raise ValueError("cursor failed to advance")
                    parts.append(page)
                    args["since"] = head
                    continue
                if parts and head != "page end":
                    raise ValueError("missing page end")
                parts.append(page if parts else answer)
                if "".join(parts) != oracle:
                    raise ValueError(f"incomplete selection {path} {names}")
                stats["verified"] += 1
                stats["paged"] += int(len(parts) > 1)
                break
            stats["requests"] += 1
            stats["minimum_ranges"] += len(ranges)
            full = size(text) + size(shlex.join(["cat", path]))
            known = size(snippets) + size(shlex.join(command))
            two = known + size(hits) + size(shlex.join(search))
            if failed:
                selected += full
            for label, num in (
                ("full", full),
                ("search_and_ranges", two),
                ("known_ranges", known),
                ("selected", selected),
            ):
                counts[label].append(num)
    return {
        "stats": dict(stats),
        "comparisons": {
            label: costs(nums, counts["selected"])
            for label, nums in counts.items()
            if label != "selected"
        },
        "refusals": failures,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="ts-selections-") as scratch:
        home = Path(scratch) / "home"
        home.mkdir()
        root = Path(scratch) / "source"
        src.materialize(root, src.REV)
        files = {
            f.relative_to(root).as_posix(): f.read_bytes().decode()
            for f in root.rglob("*.go")
        }
        report = replay(
            args.binary.resolve(strict=True), root, home, files, src.queries(root)
        )
        print(
            json.dumps(
                {"revision": src.REV, "encoding": "o200k_base", **report},
                indent=2,
                sort_keys=True,
            )
        )


if __name__ == "__main__":
    main()
