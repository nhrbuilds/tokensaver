"""Offline paired-field evidence audit on installed npm manifests. No model calls."""

import argparse
import hashlib
import json
import os
import subprocess
import tempfile
from collections import Counter
from pathlib import Path
from statistics import median

import tiktoken

from cli_path import DEFAULT_BINARY

TASK = "What are version and engines.node in package.json?"


def check(draft, version, engine):
    body, separator, end = draft.rpartition("\nTask\n")
    if not separator or end != TASK + "\n":
        return False
    lines = body.splitlines()
    if 'Selected JSON pointers in "package.json"' in lines:
        quoted = "\n".join(line[2:] for line in lines if line.startswith("> "))
        try:
            return json.loads(quoted) == {"/version": version, "/engines/node": engine}
        except ValueError:
            return False
    for pointer, value in (("/version", version), ("/engines/node", engine)):
        header = f'File "package.json" (only JSON pointer "{pointer}")'
        if lines.count(header) != 1:
            return False
        index = lines.index(header) + 1
        if index >= len(lines) or not lines[index].startswith("> "):
            return False
        try:
            if json.loads(lines[index][2:]) != value:
                return False
        except ValueError:
            return False
    return True


def run(binary, root):
    enc = tiktoken.get_encoding("o200k_base")
    inputs = {}
    rows = []
    issues = Counter()
    count = 0
    with tempfile.TemporaryDirectory(prefix="ts-manifests-") as d:
        env = {"PATH": os.environ["PATH"], "HOME": d, "TOKENSAVER_ANALYTICS": "off"}
        for path in sorted(root.rglob("package.json")):
            rel = path.relative_to(root)
            if (
                path.is_symlink()
                or not path.is_file()
                or any(p.startswith(".") for p in rel.parts)
            ):
                continue
            count += 1
            source = path.read_bytes()
            obj = json.loads(source)
            if not isinstance(obj, dict) or not isinstance(obj.get("engines"), dict):
                continue
            version, engine = obj.get("version"), obj["engines"].get("node")
            if not isinstance(version, str) or not isinstance(engine, str):
                continue
            inputs[rel.as_posix()] = hashlib.sha256(source).hexdigest()
            (Path(d) / "package.json").write_bytes(source)
            result = subprocess.run(
                [binary, "brief", "--auto", "--task", TASK],
                env=env,
                cwd=d,
                capture_output=True,
                text=True,
                timeout=20,
                check=False,
            )
            baseline = len(
                enc.encode_ordinary(source.decode() + "\nTask\n" + TASK + "\n")
            )
            cost = len(enc.encode_ordinary(result.stdout))
            ok = result.returncode == 0 and check(result.stdout, version, engine)
            if not ok:
                cost += baseline
                issues["refused" if result.returncode else "incomplete"] += 1
            rows.append((baseline, cost, ok))
    if not rows:
        raise ValueError("no applicable npm manifests")
    base = sum(a for a, _, _ in rows)
    actual = sum(b for _, b, _ in rows)
    return {
        "files": count,
        "questions": len(rows),
        "corpus": hashlib.sha256(
            json.dumps(inputs, sort_keys=True).encode()
        ).hexdigest(),
        "correct": sum(ok for _, _, ok in rows),
        "correct_smaller": sum(ok and b < a for a, b, ok in rows),
        "saved_90": sum(ok and b * 10 <= a for a, b, ok in rows),
        "fallbacks": dict(issues),
        "full": base,
        "returned_including_fallbacks": actual,
        "saved_percent": round(100 * (1 - actual / base), 2),
        "median_percent": round(100 * median(1 - b / a for a, b, _ in rows), 2),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--root", type=Path, required=True)
    args = parser.parse_args()
    print(json.dumps(run(args.binary.resolve(), args.root.resolve()), indent=2))
