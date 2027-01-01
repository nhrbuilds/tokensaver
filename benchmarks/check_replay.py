"""Replay fixed read-only commands on successive Go source snapshots. No model calls."""

import argparse
import gzip
import hashlib
import io
import json
import os
import re
import shlex
import shutil
import subprocess
import tarfile
import tempfile
from collections import Counter
from contextlib import closing
from pathlib import Path
from statistics import median

import tiktoken
from delta_replay import reconstruct as decode_delta
from search_replay import TERMS
from view_replay import MCPServer

END = "315643960648397cba7511483e8df44add98eeef"
COMMANDS = [
    [
        "rg",
        "--no-config",
        "--sort",
        "path",
        "--color=never",
        "-nF",
        "--",
        term,
        "internal",
    ]
    for term in TERMS["go"]
] + [
    ["git", "ls-files"],
    ["git", "diff", "--stat"],
    ["git", "diff", "--name-only"],
    ["git", "diff", "--check"],
]
TAG = re.compile(r"check:[A-Za-z0-9_-]{43}")
HINT = re.compile(r"tokensaver recall ([0-9a-f]{12})(?=\n?\Z)")


def normalize_id(text):
    return HINT.sub("tokensaver recall 012345abcdef", text)


def normalize(text):
    # Fixed-width examples make the cost repeatable across roots and IDs.
    text = re.sub(
        r"tokensaver recall [0-9a-f]{12}", "tokensaver recall 012345abcdef", text
    )
    return re.sub(
        r"(check|delta):[A-Za-z0-9_-]{43}",
        r"\g<1>:0AEe5dkm6xPbyWk_MKJKlCZ2S7T6KgCgZl6mrSlrIfg",
        text,
    )


def reconstruct(previous, raw, normal, result, failed):
    """Verify markers against an independent raw execution and fresh rendering."""
    head, sep, body = result.partition("\n")
    if not sep:
        raise ValueError("missing protocol header")
    if head == "check unchanged":
        if failed or previous is None or previous[1:] != (raw, normalize_id(normal)):
            raise ValueError("stale or failed execution")
        hint = HINT.search(normal)
        if normalize_id(body) != normalize_id(hint.group() + "\n" if hint else ""):
            raise ValueError("invalid refreshed recall")
        return previous, "unchanged"
    if normalize_id(body) != normalize_id(normal):
        raise ValueError("fresh body differs from ordinary command result")
    if head == "check unavailable":
        return None, "unavailable"
    if failed or not TAG.fullmatch(head):
        raise ValueError("invalid or failed result tagged")
    return (head, raw, normalize_id(body)), "full"


def verify_delta(prior, raw, normal, result, failed):
    if result.startswith("check unavailable\n"):
        return reconstruct(None, raw, normal, result, failed)
    if failed:
        raise ValueError("failed execution tagged")
    tag, text = decode_delta(result, prior[:2] if prior else None)
    if normalize_id(text) != normalize_id(normal):
        raise ValueError("wrong reconstructed command result")
    if result == "delta unchanged\n" and (not prior or prior[2] != raw):
        raise ValueError("source changed without a refreshed result")
    kind = result.partition("\n")[0].split()[-1]
    return (tag, text, raw), kind


def totals(rows):
    before = sum(r["normal"] for r in rows)
    after = sum(r["recheck"] for r in rows)
    ratios = [r["recheck"] / r["normal"] for r in rows]
    return {
        "calls": len(rows),
        "normal": before,
        "recheck": after,
        "saved_percent": round(100 * (1 - after / before), 2),
        "median_saved_percent": round(100 * (1 - median(ratios)), 2),
        "smaller": sum(x < 1 for x in ratios),
        "saved_90": sum(x <= 0.1 for x in ratios),
        "responses": dict(Counter(r["status"] for r in rows)),
    }


def report(revs, rows):
    # Keep one ordered record per command invocation. Share source digests
    # between the four arms that see the same revision and command.
    sources = {}
    groups = {}
    for r in rows:
        key = f"{r['step']}/{r['command']}"
        if sources.setdefault(key, r["raw_digest"]) != r["raw_digest"]:
            raise ValueError("raw output changed across arms")
        arm = f"{r['channel']}-{r['mode']}"
        groups.setdefault(arm, []).append(r)
    fields = [
        "step",
        "command",
        "exit",
        "status",
        "normal",
        "recheck",
        "normal_output",
        "recheck_output",
    ]
    return {
        "encoding": "o200k_base",
        "revisions": revs,
        "commands": COMMANDS,
        "totals": {name: totals(items) for name, items in groups.items()},
        "raw_sha256": sources,
        "fields": fields,
        "rows": {
            name: [[r[k] for k in fields] for r in items]
            for name, items in groups.items()
        },
    }


def snapshot(repo, root, revision):
    # Restore only regular internal/*.go sources to this temporary repository.
    # No hooks, attributes, build scripts or code from a snapshot run here.
    archive = subprocess.check_output(
        ["git", "archive", revision, "--", "internal"], cwd=repo, timeout=30
    )
    with tarfile.open(fileobj=io.BytesIO(archive), mode="r:") as tar:
        count = 0
        for item in tar:
            if not item.isfile() or not re.fullmatch(
                r"internal/(?:[\w-]+/)*[\w.-]+\.go", item.name
            ):
                continue
            target = root / item.name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(tar.extractfile(item).read())
            count += 1
    if not count:
        raise ValueError("empty source snapshot")


def run(binary, repo):
    revs = subprocess.check_output(
        ["git", "rev-list", "--first-parent", "-12", END],
        cwd=repo,
        text=True,
        timeout=20,
    ).splitlines()[::-1]
    if len(revs) != 12:
        raise ValueError("need the complete 12-commit range")
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(text):
        return len(enc.encode_ordinary(normalize(text)))

    rows = []
    with tempfile.TemporaryDirectory(prefix="tokensaver-check-") as tmp:
        home = Path(tmp)
        mcp_home = home / "mcp"
        mcp_home.mkdir()
        root = home / "project"
        root.mkdir()
        env = {
            "HOME": tmp,
            "PATH": os.environ["PATH"],
            "TOKENSAVER_ANALYTICS": "off",
            "TMPDIR": tmp,
        }

        def execute(cmd):
            p = subprocess.run(
                cmd, cwd=root, capture_output=True, check=False, timeout=40, env=env
            )
            if p.returncode not in (0, 1) or p.stderr:
                raise ValueError(
                    f"unexpected status {p.returncode} {cmd[0]} {p.stderr[:100]!r}"
                )
            return p.stdout.decode(), p.returncode

        def call(server, args):
            result = server.request(
                "tools/call", {"name": "condense", "arguments": args}
            )["result"]
            if len(result["content"]) != 1:
                raise ValueError("expected one text result")
            return result["content"][0]["text"], bool(result.get("isError"))

        execute(["git", "init", "--quiet"])
        previous = {}
        with closing(
            MCPServer(binary, root, mcp_home, cache=True, shell=True)
        ) as server:
            for step, rev in enumerate(revs):
                if step:
                    execute(["git", "add", "-A", "internal"])
                    shutil.rmtree(root / "internal")
                snapshot(repo, root, rev)
                if not step:
                    execute(["git", "add", "-A", "internal"])
                for idx, cmd in enumerate(COMMANDS):
                    raw, code = execute(cmd)
                    for channel in ("cli", "mcp"):
                        if channel == "cli":
                            base = ["tokensaver", "run", *cmd]
                            normal, exit1 = execute([binary, *base[1:]])
                            a = shlex.join(base)
                        else:
                            args = {"op": "shell", "command": cmd[0], "args": cmd[1:]}
                            normal, exit1 = call(server, args)
                            a = json.dumps(args, separators=(",", ":"))
                        for mode in ("check", "delta"):
                            key = (idx, channel, mode)
                            prior = previous.get(key)
                            since = prior[0] if prior else mode
                            if channel == "cli":
                                check = [
                                    "tokensaver",
                                    "recheck",
                                    *(
                                        ["--since", since]
                                        if prior or mode == "delta"
                                        else []
                                    ),
                                    "--",
                                    *cmd,
                                ]
                                result, exit2 = execute([binary, *check[1:]])
                                b = shlex.join(check)
                            else:
                                query = dict(args, since=since)
                                result, exit2 = call(server, query)
                                b = json.dumps(query, separators=(",", ":"))
                            if code != exit1 or code != exit2:
                                raise ValueError("command status changed")
                            verify = reconstruct if mode == "check" else verify_delta
                            previous[key], kind = verify(
                                prior, raw, normal, result, code
                            )
                            body = (
                                previous[key][1]
                                if mode == "delta" and previous[key]
                                else result
                            )
                            if kind in ("edits", "unchanged") and (
                                hint := HINT.search(body)
                            ):
                                record = (
                                    (home if channel == "cli" else mcp_home)
                                    / ".tokensaver"
                                    / "recall"
                                    / (hint[1] + ".gz")
                                )
                                if gzip.decompress(record.read_bytes()) != raw.encode():
                                    raise ValueError("refreshed recall is not current")
                            rows.append(
                                {
                                    "step": step,
                                    "mode": mode,
                                    "command": idx,
                                    "channel": channel,
                                    "status": kind,
                                    "exit": code,
                                    "raw_digest": hashlib.sha256(
                                        raw.encode()
                                    ).hexdigest(),
                                    "normal": tokens(a) + tokens(normal),
                                    "recheck": tokens(b) + tokens(result),
                                    "normal_output": tokens(normal),
                                    "recheck_output": tokens(result),
                                }
                            )
    return report(revs, rows)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[1])
    a = p.parse_args()
    data = run(a.binary.resolve(strict=True), a.repo.resolve(strict=True))
    # Put the per-request values on one line for each measurement.
    print(
        re.sub(
            r'\[\s*(\d+),\s*(\d+),\s*(\d+),\s*("[a-z]+"),\s*(\d+),\s*(\d+),\s*(\d+),\s*(\d+)\s*\]',
            lambda m: "[" + ", ".join(m.groups()) + "]",
            json.dumps(data, indent=2),
        )
    )
