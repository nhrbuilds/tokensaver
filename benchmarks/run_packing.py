"""Replay the same 27 captured commands through default and opt-in run paths."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

import console_decode
import measure
import pack_replay
import tiktoken


def replay(binary, root, templates=False):
    # Use the existing hook benchmark as the one command/status manifest.
    src = (measure.ROOT / "cmd/tokensaver/benchmarks_test.go").read_text()
    cases = {
        file: json.loads("[" + argv + "]")
        for file, argv in re.findall(
            r'^\s*\{"([^"]+\.out)", .*?, \[\]string\{(.+?)\}\},$', src, re.MULTILINE
        )
    }
    statuses = {file: int(n) for file, n in re.findall(r'"([^"]+\.out)": (\d+)', src)}
    captures = dict(pack_replay.captures())
    if set(cases) != set(captures) or len(statuses) != 5:
        raise ValueError("check command manifest")
    for line in captures["grep.out"].decode().splitlines():
        target = (root / line.split(":", 1)[0]).resolve()
        if not target.is_relative_to(root):
            raise ValueError("invalid path")
        target.parent.mkdir(parents=True, exist_ok=True)
        target.touch()
    inputs = []
    for file, argv in cases.items():
        for pack in (False, True):
            raw = (measure.ROOT / "benchmarks/commands" / file).read_text()
            inputs.append(
                json.dumps(
                    {
                        "argv": argv,
                        "exit": statuses.get(file, 0),
                        "raw": raw,
                        "pack": pack,
                        "templates": templates and pack,
                    }
                )
            )
    output = subprocess.check_output(
        [binary],
        input="\n".join(inputs),
        cwd=root,
        text=True,
        timeout=90,
        env={"PATH": os.environ["PATH"], "HOME": str(root)},
    )
    responses = list(map(json.loads, output.splitlines()))
    if len(inputs) != len(responses):
        raise ValueError("incomplete replay")
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(s):
        return len(enc.encode_ordinary(s))

    rows = []
    for i, file in enumerate(cases):
        raw = captures[file]
        default, opt = responses[2 * i : 2 * i + 2]
        if (
            not len(opt["result"].encode())
            <= len(default["result"].encode())
            <= len(raw)
        ):
            raise ValueError("expansion in " + file)
        for r in (default, opt):
            if r["original"] != len(raw):
                raise ValueError("baseline mismatch")
            if r["id"]:
                # Normalize only the random ID in the generated recall hint.
                before, sep, tail = r["result"].rpartition(
                    "tokensaver recall " + r["id"] + "\n"
                )
                if not sep:
                    raise ValueError("missing hint")
                r["result"] = before + "tokensaver recall 1b92d03a987e\n" + tail
        packed = opt["filter"] == "pack" and bool(opt["id"])
        if packed:
            if opt["recalled"] != hashlib.sha256(raw).hexdigest():
                raise ValueError("recall changed bytes")
            body = opt["result"].rsplit("\n… ", 1)[0] + "\n"
            decoded = console_decode.expand(body)
            if "\n".join(decoded) + "\n" != raw.decode():
                raise ValueError("independent expansion failed for " + file)
            if file in statuses and not opt["result"].endswith(
                f"tokensaver: exit {statuses[file]}\n"
            ):
                raise ValueError("lost exit")
        elif opt["result"] != default["result"]:
            raise ValueError("unexpected fallback " + file)
        rows.append(
            {
                "file": file,
                "raw": tokens(raw.decode()),
                "default": tokens(default["result"]),
                "opt_in": tokens(opt["result"]),
                "packed": packed,
            }
        )

    def score(a, b):
        return pack_replay.score([r[a] for r in rows], [r[b] for r in rows])

    return {
        "encoding": "o200k_base",
        "default": score("raw", "default"),
        "opt_in": score("raw", "opt_in"),
        "increment": score("default", "opt_in"),
        "cases": rows,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--binary",
        type=Path,
        required=True,
        help="go build -o <path> ./benchmarks/replay",
    )
    parser.add_argument("--templates", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="ts-run-pack-") as folder:
        print(
            json.dumps(
                replay(
                    args.binary.resolve(strict=True),
                    Path(folder).resolve(),
                    args.templates,
                ),
                indent=2,
            )
        )
