"""Compare one grouped brief with separate briefs for related error messages."""

import argparse
import json
import os
import re
import subprocess
import tempfile
from collections import Counter
from pathlib import Path

from cli_path import DEFAULT_BINARY
import scope_replay as replay
import tiktoken


def groups(files, targets):
    for (path, _), spans in sorted(targets.items()):
        raw = files[path].encode()
        for start, end in spans:
            messages = re.findall(
                r'(?:errors\.New|fmt\.Errorf)\("([^"\\%\n]{6,72})',
                raw[start:end].decode(),
            )
            words = list(
                dict.fromkeys(m.strip() for m in messages if len(m.strip()) >= 6)
            )
            for pos in range(0, len(words), 8):
                batch = words[pos : pos + 8]
                if len(batch) > 1:
                    yield batch


def measure(binary, root, files, targets, enc):
    indexed = replay.index(files, targets)
    lines = {p: t.splitlines(keepends=True) for p, t in files.items()}
    stats = Counter()

    def tokens(text):
        return len(enc.encode_ordinary(text))

    sizes = {path: tokens(text) for path, text in files.items()}

    def cost(arm, words, required):
        tasks = [f'Find functions containing "{word}"' for word in words]
        flags = [item for t in tasks for item in ("--task", t)]
        result = subprocess.run(
            [binary, "brief", "--auto", *flags],
            cwd=root,
            check=False,
            capture_output=True,
            timeout=30,
            env={
                "HOME": str(root),
                "PATH": os.environ["PATH"],
                "TOKENSAVER_ANALYTICS": "off",
            },
        )
        text = result.stdout.decode()
        expected = replay.expected_source(lines, required)
        quoted = "".join("> " + line for line in expected.splitlines(keepends=True))
        if result.returncode:
            if text:
                raise ValueError("unexpected partial result")
            stats[arm + "_refused"] += 1
            return None, tokens(result.stderr.decode())
        if not any(
            marker in text
            for marker in [
                quoted,
                "\n```\n" + expected + "```\n",
                "\n~~~\n" + expected + "~~~\n",
            ]
        ):
            raise ValueError("grouped source failed independent comparison")
        return True, tokens(text)

    for words in groups(files, targets):
        points = [replay.oracle(indexed, w)[2] for w in words]
        union = set.union(*points)
        full = sum(sizes[p] for p in {path for path, _ in union}) + sum(
            tokens(f'Find functions containing "{word}"') for word in words
        )
        stats["groups"] += 1
        stats["questions"] += len(words)
        stats["full_tokens"] += full
        separate = [
            cost("separate", [w], q) for w, q in zip(words, points, strict=True)
        ]
        ok, combined = cost("grouped", words, union)
        solo = sum(t for _, t in separate)
        if all(good for good, _ in separate):
            stats["separate_verified"] += 1
        else:
            solo += full
        if ok:
            stats["grouped_verified"] += 1
        else:
            combined += full
        stats["separate_tokens"] += solo
        stats["grouped_tokens"] += combined
        stats["smaller_than_separate"] += int(combined < solo)
        stats["at_least_90_vs_full"] += int(combined * 10 <= full)
    for label in ("full", "separate"):
        stats["saved_percent_vs_" + label] = round(
            100 * (1 - stats["grouped_tokens"] / stats[label + "_tokens"]), 2
        )
    return stats


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    args = p.parse_args()
    enc = tiktoken.get_encoding("o200k_base")
    with tempfile.TemporaryDirectory() as t:
        root = Path(t)
        replay.src.materialize(root, replay.src.REV)
        files = {
            p.relative_to(root).as_posix(): p.read_bytes().decode()
            for p in root.rglob("*.go")
        }
        report = measure(
            args.binary.resolve(), root, files, replay.src.queries(root), enc
        )
        print(
            json.dumps(
                dict(revision=replay.src.REV, encoding="o200k_base", **report), indent=2
            )
        )
