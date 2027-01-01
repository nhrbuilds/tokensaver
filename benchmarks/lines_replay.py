"""Check raw CLI line rechecks across the same 12 revisions as check_replay."""

import argparse
import base64
import hashlib
import json
import os
import re
import shlex
import shutil
import subprocess
import tempfile
from pathlib import Path

import check_replay as checks
import tiktoken
from delta_replay import lines


def revision(rows, volatile):
    h = hashlib.sha256()
    for i, row in enumerate(rows, 1):
        h.update(bytes(32) if i in volatile else hashlib.sha256(row.encode()).digest())
    return "lines:" + base64.urlsafe_b64encode(h.digest()).decode().rstrip("=")


def positions(spec):
    result = set()
    last = 0
    for part in spec.split(","):
        if not re.fullmatch(r"[1-9][0-9]{0,4}(?:-[1-9][0-9]{0,4})?", part):
            raise ValueError("bad position")
        a, _, b = part.partition("-")
        start, end = int(a), int(b or a)
        if not last < start <= end <= 10000:
            raise ValueError("bad interval")
        result.update(range(start, end + 1))
        last = end
    return result


def unpack(text):
    prefix = ""
    remaining = 0
    out = []
    size = 0
    for row in lines(text):
        if remaining:
            row = prefix + row
            remaining -= 1
        elif row.startswith("@"):
            number, sep, prefix = row[1:-1].partition(" ")
            if (
                not sep
                or not row.endswith("\n")
                or not prefix
                or not number.isdecimal()
            ):
                raise ValueError("bad block header")
            remaining = int(number)
            if remaining < 3 or remaining > 10000:
                raise ValueError("bad block count")
            continue
        size += len(row)
        if size > 262144:
            raise ValueError("block output too large")
        out.append(row)
    if remaining:
        raise ValueError("incomplete block")
    return "".join(out)


def decode(text, previous=None):
    """Return a verified (tag, unfiltered output, volatile positions) tuple.

    Call only on successful responses. Handle 'check unavailable' separately.
    Excluded lines have no checksum and must always be fresh insertions.
    """
    if previous:
        tag, old, omitted = previous
        rows = lines(old)
        if (
            not omitted.issubset(range(1, len(rows) + 1))
            or revision(rows, omitted) != tag
        ):
            raise ValueError("invalid base")
        if text == "lines unchanged\n" and not omitted:
            return previous
    head, lf, data = text.partition("\n")
    fields = head.split(" ")
    if not lf or len(fields) not in (2, 3):
        raise ValueError("missing header")
    tag, mode = fields[:2]
    skip = positions(fields[2]) if len(fields) == 3 else set()
    if mode in ("full", "blocks"):
        rows = lines(unpack(data) if mode == "blocks" else data)
    elif mode in ("edits", "grouped") and previous:
        edits = json.loads(data)
        if not isinstance(edits, list) or not edits:
            raise ValueError("empty edits")
        # Keep each line's origin for the independent no-reuse check.
        origin = list(range(1, len(rows) + 1))
        bound = len(rows)
        for edit in reversed(edits):
            if not isinstance(edit, list) or len(edit) != 3:
                raise ValueError("bad edit")
            start, count, insert = edit
            if (
                type(start) is not int
                or type(count) is not int
                or count < 0
                or start < 1
                or start - 1 + count > bound
                or not isinstance(insert, str)
            ):
                raise ValueError("bad edit range")
            bound = start - 1
            new = lines(unpack(insert) if mode == "grouped" else insert)
            rows[bound : bound + count] = new
            origin[bound : bound + count] = [None] * len(new)
        if omitted.intersection(origin) or any(
            i in skip and prior is not None for i, prior in enumerate(origin, 1)
        ):
            raise ValueError("volatile row was reused")
    else:
        raise ValueError("expected full or edits against a retained base")
    data = "".join(rows)
    if (
        rows != lines(data)
        or not skip.issubset(range(1, len(rows) + 1))
        or revision(rows, skip) != tag
    ):
        raise ValueError("wrong line index")
    return tag, data, skip


def replay(binary, repo):
    baseline = json.loads(Path(__file__).with_name("check-replay.json").read_text())
    if baseline["commands"] != checks.COMMANDS:
        raise ValueError("changed command schedule")
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(text):
        return len(enc.encode_ordinary(text))

    rows = []
    previous = {}
    with tempfile.TemporaryDirectory(prefix="ts-lines-") as tmp:
        home = Path(tmp)
        root = home / "project"
        root.mkdir()
        env = {
            "HOME": tmp,
            "PATH": os.environ["PATH"],
            "TOKENSAVER_ANALYTICS": "off",
            "TMPDIR": tmp,
        }

        def call(argv):
            return subprocess.check_output(
                argv, cwd=root, env=env, timeout=45, stderr=subprocess.PIPE
            ).decode()

        call(["git", "init", "--quiet"])
        for step, rev in enumerate(baseline["revisions"]):
            if step:
                call(["git", "add", "-A", "internal"])
                shutil.rmtree(root / "internal")
            checks.snapshot(repo, root, rev)
            if not step:
                call(["git", "add", "-A", "internal"])
            for i, cmd in enumerate(checks.COMMANDS):
                raw = call(cmd)
                if (
                    hashlib.sha256(raw.encode()).hexdigest()
                    != baseline["raw_sha256"][f"{step}/{i}"]
                ):
                    raise ValueError("raw output changed since the baseline")
                prior = previous.get(i)
                tail = [
                    "recheck",
                    "--since",
                    prior[0] if prior else "lines",
                    "--",
                    *cmd,
                ]
                reply = call([binary, *tail])
                if reply.startswith("check unavailable\n"):
                    current = reply.partition("\n")[2]
                    previous.pop(i, None)
                    mode = "unavailable"
                else:
                    previous[i] = decode(reply, prior)
                    current = previous[i][1]
                    mode = reply.split("\n", 1)[0].split()[1]
                if current != raw:
                    raise ValueError("incorrect reconstructed output")

                def normalize(s):
                    return re.sub(
                        r"lines:[A-Za-z0-9_-]{43}",
                        "lines:0AEe5dkm6xPbyWk_MKJKlCZ2S7T6KgCgZl6mrSlrIfg",
                        s,
                    )

                rows.append(
                    [
                        step,
                        i,
                        mode,
                        tokens(shlex.join(cmd)) + tokens(raw),
                        tokens(normalize(shlex.join(["tokensaver", *tail])))
                        + tokens(normalize(reply)),
                        tokens(raw),
                        tokens(normalize(reply)),
                    ]
                )
    return report(rows)


def report(rows):
    data = []
    for k, (step, i, mode, before, after, raw, reply) in enumerate(rows):
        if (step, i) != divmod(k, len(checks.COMMANDS)) or mode not in {
            "full",
            "blocks",
            "grouped",
            "unavailable",
            "edits",
            "unchanged",
        }:
            raise ValueError("wrong schedule or mode")
        data.append(
            {
                "normal": before,
                "recheck": after,
                "status": mode,
                "raw": raw,
                "reply": reply,
            }
        )
    if len(data) != 144:
        raise ValueError("incomplete replay")
    return {
        "encoding": "o200k_base",
        "end": checks.END,
        "all": checks.totals(data),
        "repeats": checks.totals(data[12:]),
        "raw_output": sum(x["raw"] for x in data),
        "returned_output": sum(x["reply"] for x in data),
        "fields": [
            "step",
            "command",
            "mode",
            "native",
            "recheck",
            "raw_output",
            "response_output",
        ],
        "rows": rows,
    }


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[1])
    args = p.parse_args()
    report_data = replay(
        args.binary.resolve(strict=True), args.repo.resolve(strict=True)
    )
    print(json.dumps(report_data, indent=2))
