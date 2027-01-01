"""Check both pack transports and charge failed MCP lookups a full fallback."""

import argparse
import hashlib
import json
import os
import subprocess
import tempfile
from contextlib import closing
from pathlib import Path
from statistics import median

import measure
import tiktoken
import view_replay


def captures():
    entries = sorted((measure.ROOT / "benchmarks" / "commands").glob("*.out"))
    if len(entries) != 27:
        raise ValueError("expected 27 command captures")
    for path in entries:
        raw = path.read_bytes()
        if path.name == "go-test.out":
            raw = "".join(
                json.loads(line).get("Output", "") for line in raw.splitlines()
            ).encode()
        yield path.name, raw


def score(before, after):
    if not before or len(before) != len(after) or min(before) <= 0:
        raise ValueError("missing comparison")
    rates = [100 * (1 - b / a) for a, b in zip(before, after, strict=True)]
    return {
        "original": sum(before),
        "returned": sum(after),
        "saved_percent": round(100 * (1 - sum(after) / sum(before)), 2),
        "median_percent": round(median(rates), 2),
        "smaller": sum(rate > 0 for rate in rates),
        "saved_90": sum(10 * b <= a for a, b in zip(before, after, strict=True)),
    }


def replay(binary, home, root):
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(data):
        return len(enc.encode_ordinary(data.decode()))

    def run(raw, *args):
        return subprocess.check_output(
            [binary, "pack", *args],
            input=raw,
            timeout=10,
            cwd=root,
            env={**os.environ, "HOME": str(home), "TOKENSAVER_ANALYTICS": "off"},
        )

    rows = []
    with closing(view_replay.MCPServer(binary, root, home)) as server:
        for name, raw in captures():
            (root / name).write_bytes(raw)
            packed = run(raw)
            if run(packed, "--expand") != raw or len(packed) > len(raw):
                raise ValueError(f"round trip failed for {name}")
            if packed != raw:
                header, _, body = packed.decode().partition("\n")
                if header.startswith("[tokensaver pack v3 "):
                    decoded = measure.expand_cycles(body)
                elif header.startswith(
                    ("[tokensaver pack v1 ", "[tokensaver pack v2 ")
                ):
                    decoded = measure.expand(
                        body, tables=header.startswith("[tokensaver pack v2 ")
                    )
                else:
                    raise ValueError("unrecognized pack version")
                if "\n".join(decoded) + "\n" != raw.decode():
                    raise ValueError(f"independent expansion failed for {name}")
            args = {"op": "pack", "path": name, "since": "page"}
            baseline = tokens(raw) + tokens(("cat " + name).encode())
            parts = []
            cost = 0
            why = None
            for calls in range(1, 101):
                reply = server.request(
                    "tools/call", {"name": "condense", "arguments": args}
                )
                failed = reply["result"].get("isError", False)
                answer = (
                    reply["result"]["content"][0]["text"]
                    if failed
                    else view_replay.response_text(reply)
                )
                cost += sum(view_replay.token_counts(args, answer, enc).values())
                if failed:
                    if "budget" not in answer and "sensitive" not in answer:
                        raise ValueError(answer)
                    why = "budget" if "budget" in answer else "sensitive"
                    cost += baseline
                    break
                head, _, part = answer.partition("\n")
                if head.startswith("page:"):
                    if not part:
                        raise ValueError("empty page")
                    args["since"] = head
                    parts.append(part)
                    continue
                if parts and head != "page end":
                    raise ValueError("missing final header")
                parts.append(part if head == "page end" else answer)
                if "".join(parts).encode() != packed:
                    raise ValueError("MCP/CLI mismatch " + name)
                break
            else:
                raise ValueError("too many pages")
            rows.append(
                {
                    "file": name,
                    "sha256": hashlib.sha256(raw).hexdigest(),
                    "original": tokens(raw),
                    "packed": tokens(packed),
                    "native": baseline,
                    "mcp": cost,
                    "calls": calls,
                    "refusal": why,
                }
            )
    return {
        "encoding": "o200k_base",
        "cases": rows,
        "cli_output": score([r["original"] for r in rows], [r["packed"] for r in rows]),
        "mcp_with_fallback": score(
            [r["native"] for r in rows], [r["mcp"] for r in rows]
        ),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="ts-packing-") as tmp:
        home, root = Path(tmp) / "home", Path(tmp) / "project"
        home.mkdir()
        root.mkdir()
        print(
            json.dumps(
                replay(args.binary.resolve(strict=True), home, root),
                indent=2,
                sort_keys=True,
            )
        )


if __name__ == "__main__":
    main()
