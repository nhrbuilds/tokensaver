"""Replay real function questions offline, with full-read fallback charged in full."""

import argparse
import json
import os
import re
import subprocess
import sys
import tempfile
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

import tiktoken

from cli_path import DEFAULT_BINARY

REPO = Path(__file__).resolve().parents[1]
REV = "315643960648397cba7511483e8df44add98eeef"


def materialize(root, rev):
    def git(*args):
        return subprocess.check_output(["git", *args], cwd=REPO)

    # Materialize only regular Go production sources. No code from this tree runs.
    for record in git("ls-tree", "-r", "-z", rev, "internal").split(b"\0"):
        if not record:
            continue
        info, name = record.decode().split("\t", 1)
        mode, _, oid = info.split()
        if (
            mode not in ("100644", "100755")
            or not name.endswith(".go")
            or name.endswith("_test.go")
        ):
            continue
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(git("cat-file", "blob", oid))


def queries(root):
    targets = defaultdict(list)
    lines = subprocess.check_output(
        ["go", "run", "./benchmarks/source", str(root)], cwd=REPO
    )
    for line in lines.splitlines():
        obj = json.loads(line)
        targets[obj["Path"], obj["Name"]].append((obj["Start"], obj["End"]))
    if not targets:
        raise ValueError("empty source set")
    return targets


def check(raw, name, spans, draft):
    lines = draft.split("\n")
    evidence = []
    fence = None
    source = raw.decode().split("\n")
    previous = 0
    first = last = 0
    block = []
    for line in lines:
        marker = re.fullmatch(r"(```|~~~|@@)L([0-9]+)-([0-9]+)", line)
        if fence and (line == fence or (marker and marker[1] == "@@")):
            if block != source[first - 1 : last]:
                raise ValueError("source range disagrees with line numbers")
            evidence.extend(block)
            previous = last
            if line == fence:
                fence = None
                continue
        elif fence:
            block.append(line)
            continue
        if marker:
            first, last = map(int, marker.groups()[1:])
            if first <= previous or last < first or last > len(source):
                raise ValueError("invalid or overlapping range")
            if not fence:
                if marker[1] == "@@":
                    raise ValueError("source marker without block")
                fence = marker[1]
            block = []
        elif line.startswith("> "):
            evidence.append(line[2:])
    if fence:
        raise ValueError("unclosed evidence block")
    evidence = "\n".join(evidence)
    for start, end in spans:
        if raw[start:end].decode() not in evidence:
            raise ValueError("declaration omitted or modified")
    lines = Counter(evidence.split("\n"))
    mentions = Counter(s for s in raw.decode().split("\n") if name in s)
    if mentions - lines:
        raise ValueError("literal mention omitted or modified")


def measure(binary, root, targets, enc):
    sizes = {}
    results = []
    env = {"PATH": os.environ["PATH"], "HOME": str(root), "TOKENSAVER_ANALYTICS": "off"}
    for (path, name), spans in targets.items():
        raw = (root / path).read_bytes()
        if path not in sizes:
            sizes[path] = len(enc.encode_ordinary(raw.decode()))
        task = f"Explain `{name}` in {path}."
        original = sizes[path] + len(enc.encode_ordinary(task))
        p = subprocess.run(
            [str(binary), "brief", "--auto", "--task", task],
            cwd=root,
            env=env,
            check=False,
            capture_output=True,
            timeout=15,
        )
        draft = p.stdout.decode()
        prepared = p.returncode == 0
        if prepared:
            if not draft.endswith("\nTask\n" + task + "\n"):
                raise ValueError("question changed")
            try:
                check(raw, name, spans, draft)
            except ValueError as err:
                raise ValueError(f"{path} {name}: {err}") from err
            used = len(enc.encode_ordinary(draft))
        else:
            if draft:
                raise ValueError("unexpected partial response")
            print("Fallback", path, name, p.stderr.decode().strip(), file=sys.stderr)
            used = original
        results.append((original, used, prepared))
    before = sum(a for a, b, p in results)
    after = sum(b for a, b, p in results)
    return {
        "files": len(sizes),
        "questions": len(results),
        "declarations": sum(map(len, targets.values())),
        "prepared": sum(p for a, b, p in results),
        "cheaper": sum(b < a for a, b, p in results),
        "cheaper90": sum(10 * b <= a for a, b, p in results),
        "original": before,
        "returned": after,
        "saved_percent": round(100 * (1 - after / before), 2),
        "median_percent": round(100 * median(1 - b / a for a, b, p in results), 2),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--rev", default=REV)
    args = parser.parse_args()
    enc = tiktoken.get_encoding("o200k_base")
    with tempfile.TemporaryDirectory(prefix="ts-source-") as tmp:
        root = Path(tmp)
        materialize(root, args.rev)
        targets = queries(root)
        print(json.dumps(measure(args.binary.resolve(), root, targets, enc), indent=2))


if __name__ == "__main__":
    main()
