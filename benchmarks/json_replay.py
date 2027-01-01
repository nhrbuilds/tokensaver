"""Compare exact JSON lookups against full reads, jq and individual MCP calls."""

import argparse
import hashlib
import json
import os
import subprocess
import tempfile
from contextlib import closing
from pathlib import Path
from statistics import median

import tiktoken

from cli_path import DEFAULT_BINARY
from view_replay import ENCODING, MCPServer, token_counts

POINTERS = ["/version", "/engines/node"]
NAME = "package.json"


def report(rows):
    if not rows:
        raise ValueError("no applicable manifests")
    totals = {key: sum(row[key] for row in rows) for key in rows[0]}
    comparisons = {}
    for new, old in [
        ("combined_result", "full_result"),
        ("combined_result", "jq_result"),
        ("combined_result", "separate_results"),
        ("combined_exchange", "separate_exchanges"),
    ]:
        ratios = [r[new] / r[old] for r in rows]
        comparisons[f"{new}_vs_{old}"] = {
            "saved_percent": round(100 * (1 - totals[new] / totals[old]), 2),
            "median_saved_percent": round(100 * (1 - median(ratios)), 2),
            "smaller": sum(x < 1 for x in ratios),
            "saved_90": sum(x <= 0.1 for x in ratios),
        }
    return {"verified": len(rows), "tokens": totals, "comparisons": comparisons}


def check(binary, server, env, root, source, expected, enc):
    def run(args):
        return subprocess.run(
            args,
            env=env,
            cwd=root,
            capture_output=True,
            text=True,
            timeout=20,
            check=True,
        ).stdout

    def count(text):
        return len(enc.encode_ordinary(text))

    (root / NAME).write_bytes(source)
    cli = run([binary, "json", NAME, *POINTERS])
    jq = run(["jq", "-c", "[.version,.engines.node]", NAME])
    separate = []
    for pointer, want in zip(POINTERS, expected, strict=True):
        args = {"op": "json", "path": NAME, "pointer": pointer}
        result = server.call(args)
        if json.loads(result) != want:
            raise ValueError("incorrect individual value")
        separate.append(token_counts(args, result, enc))
    args = {"op": "json", "path": NAME, "args": POINTERS}
    combined = server.call(args)
    if (
        cli != combined + "\n"
        or json.loads(jq) != expected
        or json.loads(combined) != expected
    ):
        raise ValueError("JSON lookup mismatch")
    return {
        "full_result": count(source.decode()),
        "jq_result": count(jq),
        "separate_results": sum(item["response_tokens"] for item in separate),
        "combined_result": count(combined),
        "separate_exchanges": sum(sum(item.values()) for item in separate),
        "combined_exchange": sum(token_counts(args, combined, enc).values()),
    }


def replay(binary, root):
    enc = tiktoken.get_encoding(ENCODING)
    inputs = {}
    rows = []
    files = 0
    with tempfile.TemporaryDirectory(prefix="ts-json-replay-") as directory:
        work = Path(directory)
        env = {
            "PATH": os.environ["PATH"],
            "HOME": directory,
            "TOKENSAVER_ANALYTICS": "off",
        }
        with closing(MCPServer(binary, work, work)) as server:
            for path in sorted(root.rglob(NAME)):
                rel = path.relative_to(root)
                if (
                    path.is_symlink()
                    or not path.is_file()
                    or any(p.startswith(".") for p in rel.parts)
                ):
                    continue
                files += 1
                source = path.read_bytes()
                doc = json.loads(source)
                if not isinstance(doc, dict) or not isinstance(
                    doc.get("engines"), dict
                ):
                    continue
                expected = [doc.get("version"), doc["engines"].get("node")]
                if not all(isinstance(s, str) for s in expected):
                    continue
                inputs[rel.as_posix()] = hashlib.sha256(source).hexdigest()
                rows.append(check(binary, server, env, work, source, expected, enc))
    return {
        "encoding": ENCODING,
        "files": files,
        "corpus": hashlib.sha256(
            json.dumps(inputs, sort_keys=True).encode()
        ).hexdigest(),
        **report(rows),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--root", type=Path, required=True)
    args = parser.parse_args()
    print(json.dumps(replay(args.binary.resolve(), args.root.resolve()), indent=2))
