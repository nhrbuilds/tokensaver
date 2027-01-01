"""Check per-file MCP results against Git history, offline. No agent calls."""

import argparse
import base64
import hashlib
import itertools
import json
import re
import subprocess
import tempfile
from collections import Counter
from contextlib import closing
from pathlib import Path

import pack_replay
import paired_files
import source_questions
import tiktoken
import view_replay

REPO = Path(__file__).resolve().parents[1]
REV = source_questions.REV
COUNT = 60


def git(*args):
    return subprocess.check_output(
        ["git", "--literal-pathspecs", "-c", "core.quotePath=true", *args],
        cwd=REPO,
        timeout=20,
    )


def changes(parent, rev):
    options = [
        "diff",
        "--no-renames",
        "--no-ext-diff",
        "--no-textconv",
        "--no-color",
        "--src-prefix=a/",
        "--dst-prefix=b/",
        "--abbrev=12",
        "--unified=3",
        "--diff-algorithm=myers",
    ]
    paths = (
        git(*options, "--name-only", "-z", parent, rev, "--")
        .decode()
        .rstrip("\0")
        .split("\0")
    )
    raw = git(*options, parent, rev, "--")
    by_file = {path: git(*options, parent, rev, "--", path) for path in paths}
    if not all(by_file.values()) or b"".join(by_file.values()) != raw:
        raise ValueError("git pathspec reference did not reconstruct commit")
    return raw, by_file


# Cursors bind the temporary root. Normalize their random digest, keeping the
# byte offset, field names and token cost of a representative opaque ID.
def count(args, body, enc):
    def stable(text):
        return re.sub(
            r"^page:(\d+):[\w-]{43}(?=\n|$)", lambda m: f"page:{m[1]}:{CURSOR}", text
        )

    return view_replay.token_counts(
        dict(args, since=stable(args["since"])), stable(body), enc
    )


CURSOR = (
    base64.urlsafe_b64encode(hashlib.sha256(b"diff replay").digest())
    .decode()
    .rstrip("=")
)


def hunk_query(part, first):
    """Choose a changed identifier without consulting compression or tool results."""
    lines = part.split(b"\n")[:-1]
    starts = [i for i, line in enumerate(lines) if line.startswith(b"@@ ")]
    if not starts:
        return None
    words = [
        word
        for line in lines[starts[0] :]
        if line.startswith((b"+", b"-"))
        for word in re.findall(rb"[a-zA-Z_][a-zA-Z_0-9]{3,63}", line[1:])
    ]
    if not words:
        return None
    needle = words[len(words) // 2]
    spans = [[0, starts[0]]]
    kept = 0
    for a, b in zip(starts, starts[1:] + [len(lines)], strict=True):
        if any(needle in line for line in lines[a:b]):
            kept += 1
            if spans[-1][1] == a:
                spans[-1][1] = b
            else:
                spans.append([a, b])
    header = f'"review.diff"\n{kept}/{len(starts)} hunks matching "{needle.decode()}"\n'.encode()
    expected = header + b"".join(
        f"L{first + a}-{first + b - 1}\n".encode() + b"\n".join(lines[a:b]) + b"\n"
        for a, b in spans
    )
    return needle.decode(), expected, len(starts)


class Study:
    def __init__(self):
        self.full = []
        self.specific = []
        self.whole_cost = []
        self.git_cost = []
        self.failures = Counter()
        self.requests = self.single = 0

    def record_error(self, body):
        reason = next(
            (r for r in ("sensitive", "budget", "Git patch", "too long") if r in body),
            "other",
        )
        self.failures[reason] += 1

    def measure(self, server, enc, args, expected, cost, part_cost):
        reply, charge, calls = paired_files.retry_pages(
            server, args, enc, on_error=self.record_error, counter=count
        )
        self.requests += calls
        ok = reply is not None and reply.encode() == expected
        if reply is not None and not ok:
            self.failures["mismatch"] += 1
        self.single += ok and calls == 1
        self.full.append(cost)
        self.specific.append(part_cost)
        self.whole_cost.append(charge if ok else charge + cost)
        self.git_cost.append(charge if ok else charge + part_cost)

    def report(self):
        return {
            "paths": len(self.full),
            "exact": len(self.full) - sum(self.failures.values()),
            "failures": dict(self.failures),
            "one_call_exact": self.single,
            "calls": self.requests,
            "vs_whole_patch": pack_replay.score(self.full, self.whole_cost),
            "vs_git_path_output": pack_replay.score(self.specific, self.git_cost),
        }


def run(binary):
    enc = tiktoken.get_encoding(view_replay.ENCODING)
    revs = (
        git("rev-list", "--first-parent", "--max-count=" + str(COUNT), REV)
        .decode()
        .splitlines()
    )
    if (
        len(revs) != COUNT
        or git("rev-parse", "--is-shallow-repository").strip() != b"false"
    ):
        raise ValueError("need full benchmark history")
    files, hunks = Study(), Study()
    multi_before, multi_after = [], []
    corpus = hashlib.sha256()
    whole = 0
    with tempfile.TemporaryDirectory(prefix="ts-diff-replay-") as tmp:
        root = Path(tmp)
        with closing(view_replay.MCPServer(binary, root, root)) as server:
            for rev, parent in itertools.pairwise(revs):
                raw, changeset = changes(parent, rev)
                corpus.update(raw)
                (root / "review.diff").write_bytes(raw)
                cost = sum(
                    view_replay.token_counts(
                        {"op": "read", "path": "review.diff"}, raw.decode(), enc
                    ).values()
                )
                whole += cost
                line = 1
                for path, part in changeset.items():
                    args = {
                        "op": "select",
                        "name": "changes",
                        "path": "review.diff",
                        "args": [path],
                    }
                    part_cost = len(enc.encode_ordinary(part.decode()))
                    last = line + part.count(b"\n") - 1
                    expected = f'"review.diff"\nL{line}-{last}\n'.encode() + part
                    files.measure(server, enc, args, expected, cost, part_cost)
                    q = hunk_query(part, line)
                    if q:
                        literal, want, n = q
                        request = dict(args, match=literal)
                        hunks.measure(server, enc, request, want, cost, part_cost)
                        if n > 1:
                            multi_before.append(part_cost)
                            multi_after.append(hunks.git_cost[-1])
                    line = last + 1
    return {
        "revision": REV,
        "git": git("--version").decode().strip(),
        "corpus": corpus.hexdigest(),
        "commits": len(revs) - 1,
        "whole_history_read_once": whole,
        "changes": files.report(),
        "hunks": hunks.report(),
        "multiple_hunks_vs_git_path": {
            "paths": len(multi_before),
            **pack_replay.score(multi_before, multi_after),
        },
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    print(json.dumps(run(parser.parse_args().binary.resolve(strict=True)), indent=2))
