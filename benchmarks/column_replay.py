"""Compare literal excerpts against complete lines and locations on npm bundles."""

import argparse
import json
import os
import subprocess
import tempfile
from contextlib import closing
from pathlib import Path

import tiktoken
from search_replay import HINT, TERMS, expand, summary
from search_replay import run as run_search
from view_replay import MCPServer


def expected(path, data, term, radius):
    """Build the exact expected output in character space, independent of Go."""
    if not term or radius < 1:
        raise ValueError("need a literal and a radius")
    rows = [
        f'"{path}" excerpts ±{radius} chars, 1-based line and byte ranges/line bytes\n'
    ]
    count = 0
    lines = data.decode().split("\n")
    for number, line in enumerate(lines, 1):
        if number < len(lines):
            line = line.removesuffix("\r")
        spans = []
        pos = 0
        while (hit := line.find(term, pos)) >= 0:
            count += 1
            start, end = max(0, hit - radius), min(len(line), hit + len(term) + radius)
            if spans and spans[-1][1] >= start:
                start = spans.pop()[0]
            spans.append((start, end))
            pos = hit + 1
        if not spans:
            continue
        length = len(line.encode())
        offset = prev = 0
        for start, end in spans:
            offset += len(line[prev:start].encode())
            body = line[start:end]
            last = offset + len(body.encode())
            rows.append(f"L{number} B{offset + 1}-{last}/{length}: {body}\n")
            offset, prev = last, end
    if not count:
        raise ValueError("discovered file without a match")
    return "".join(rows), count


def pages(server, args, tokens):
    request = dict(args, since="page")
    chunks = []
    cost = 0
    for n in range(1, 10001):
        result = server.call(request)
        cost += tokens(result)
        header, _, body = result.partition("\n")
        if header.startswith("page:"):
            if not body or request["since"] == header:
                raise ValueError("empty or stuck page")
            chunks.append(body)
            request["since"] = header
        elif header == "page end":
            return "".join(chunks) + body, cost, n
        elif n == 1:
            return result, cost, n
        else:
            raise ValueError("missing continuation")
    raise ValueError("too many pages")


def run(binary, root, radius=80):
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(text):
        return len(enc.encode_ordinary(text))

    searches = run_search(binary, root)["rows"]
    queries = []
    cases = []
    with (
        tempfile.TemporaryDirectory(prefix="ts-columns-") as tmp,
        closing(MCPServer(binary, root, tmp)) as server,
    ):
        env = {
            "HOME": tmp,
            "PATH": os.environ["PATH"],
            "TOKENSAVER_ANALYTICS": "off",
            "LC_ALL": "C",
        }

        def command(args, search=False):
            p = subprocess.run(
                args, check=False, cwd=root, env=env, capture_output=True, timeout=40
            )
            if p.stderr or (
                p.returncode and not (search and p.returncode == 1 and not p.stdout)
            ):
                raise ValueError(f"failed command {args}: {p.stderr[:180]!r}")
            return p.stdout.decode()

        for term in TERMS["js"]:
            base = ["rg", "--no-config", "--sort", "path", "--color=never", "-F"]
            suffix = ["--", term, "node_modules"]
            discover = command([*base, "-l", "-g", "*.min.js", *suffix], True)
            regular = [*base, "-n", "-g", "*.js", "-g", "!*.min.js", *suffix]
            rest = command(regular, True)
            compact = command([binary, "run", *regular], True)
            if rest != compact:
                hint = HINT.search(compact)
                if not hint or expand(compact[: hint.start()]) != rest:
                    raise ValueError("unverified regular search")
                compact = compact[: hint.start(3)] + "012345abcdef\n"
            raw = command([*base, "-n", "-g", "*.js", *suffix], True)
            raw_rows = rest.splitlines(keepends=True)
            total = tokens(discover) + tokens(compact)
            for path in discover.splitlines():
                source = root / path
                if not source.resolve().is_relative_to(root) or source.is_symlink():
                    raise ValueError("unexpected path")
                want, count = expected(path, source.read_bytes(), term, radius)
                full = command([*base, "-nH", "--", term, path])
                raw_rows.extend(full.splitlines(keepends=True))
                locations = command([*base, "-nHo", "--column", "--", term, path])
                cli = command(
                    [
                        binary,
                        "select",
                        "--columns",
                        str(radius),
                        "--max-chars",
                        "262144",
                        "--max-lines",
                        "10000",
                        "-m",
                        term,
                        "--",
                        path,
                    ]
                )
                reply, cost, calls = pages(
                    server,
                    {
                        "op": "select",
                        "name": "columns",
                        "path": path,
                        "context": radius,
                        "match": term,
                    },
                    tokens,
                )
                if reply != want or cli != want:
                    raise ValueError(f"incomplete selection for {path} {term}")
                total += cost
                cases.append(
                    {
                        "path": path,
                        "pattern": term,
                        "matches": count,
                        "rg": tokens(full),
                        "locations": tokens(locations),
                        "cli": tokens(cli),
                        "tokensaver": cost,
                        "pages": calls,
                    }
                )
            row = next(
                r
                for r in searches
                if r["path"] == "node_modules" and r["pattern"] == term
            )
            if row["rg"] != tokens(raw) or sorted(raw_rows) != sorted(
                raw.splitlines(keepends=True)
            ):
                raise ValueError("search partition did not cover the original results")
            row["tokensaver"] = total
            queries.append(
                {
                    "pattern": term,
                    "discovery": tokens(discover),
                    "regular": tokens(compact),
                    "rg": row["rg"],
                    "mixed": total,
                }
            )
    if not cases:
        raise ValueError("expected minified dependencies")
    return {
        "encoding": "o200k_base",
        "radius": radius,
        "bundles": summary(cases, "rg"),
        "locations": summary(cases, "locations"),
        "mixed": summary(searches, "rg"),
        "queries": queries,
        "rows": cases,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--npm", default=Path("/usr/lib/node_modules/npm"), type=Path)
    args = parser.parse_args()
    print(
        json.dumps(
            run(args.binary.resolve(strict=True), args.npm.resolve(strict=True)),
            indent=2,
        )
    )
