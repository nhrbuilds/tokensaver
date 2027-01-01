"""Verify location maps, per-file counts and totals on local trees. No model calls."""

import argparse
import json
import subprocess
import sysconfig
import tempfile
from contextlib import closing
from pathlib import Path

import tiktoken
from search_replay import TERMS, summary
from view_replay import MCPServer, token_counts

EXTENSIONS = {"js": "js,jsx,mjs,cjs", "py": "py,pyi,pyw", "go": "go"}


def query(root, language, term, flags):
    patterns = [f"--glob=*.{ext}" for ext in EXTENSIONS[language].split(",")]
    run = subprocess.run(
        [
            "rg",
            "--no-config",
            "--no-ignore",
            "--sort=path",
            "--color=never",
            "-F",
            flags,
            *patterns,
            "--",
            term,
            ".",
        ],
        cwd=root,
        check=False,
        capture_output=True,
        timeout=30,
    )
    if run.returncode not in (0, 1) or run.stderr:
        raise RuntimeError("ripgrep failed")
    return run.stdout.decode().replace("\n./", "\n").removeprefix("./")


def lines(raw):
    hits = {}
    for row in raw.removesuffix("\n").split("\n") if raw else []:
        path, n, _ = row.split(":", 2)
        hits.setdefault(path, []).append(int(n))
    return hits


def windows(raw, term, radius=12):
    """Build the expected excerpt lines in character space before measuring bytes."""
    rows = []
    previous = None
    for line in raw.removesuffix("\n").split("\n") if raw else []:
        path, n, row = line.removesuffix("\r").split(":", 2)
        if previous != path:
            rows.append(json.dumps(path, ensure_ascii=False))
            previous = path
        pos = 0
        spans = []
        while (pos := row.find(term, pos)) >= 0:
            a, b = max(pos - radius, 0), min(pos + len(term) + radius, len(row))
            if spans and spans[-1][1] >= a:
                spans[-1] = (spans[-1][0], b)
            else:
                spans.append((a, b))
            pos += 1
        if not spans:
            raise ValueError("baseline has an unrelated line")
        size = len(row.encode())
        for a, b in spans:
            left = len(row[:a].encode())
            val = row[a:b]
            label = (
                n
                if val == row
                else f"{n} B{left + 1}-{left + len(val.encode())}/{size}"
            )
            rows.append(label + ":" + val)
    return rows


def entries(row):
    prefix = ""
    decoder = json.JSONDecoder()
    if row.startswith("in "):
        prefix, offset = decoder.raw_decode(row[3:])
        if not prefix.endswith("/"):
            raise ValueError("bad directory")
        row = row[3 + offset :].lstrip()
    while row:
        path, offset = decoder.raw_decode(row)
        fields, sep, tail = row[offset:].partition(' "')
        yield prefix + path, fields
        row = '"' + tail if sep else ""


def verify(text, terms, expected, mode, deps, excerpts=None):
    rows = text.split("\n")
    header = (
        "Indexed source"
        + (" + dependencies/builds" if deps else "")
        + " · "
        + {
            "": "matching lines (1-based)",
            "counts": "matching line counts",
            "columns": "excerpts ±12 chars · line Bfirst-last/bytes (1-based)",
            "summary": "matching line totals",
        }[mode]
    )
    multi = len(terms) > 1
    for number, (term, files) in enumerate(zip(terms, expected, strict=True), 1):
        if multi:
            header += f"\n{number} {json.dumps(term, ensure_ascii=False)}"
        header += f": files={len(files)} lines={sum(map(len, files.values()))}"
    if mode == "columns":
        if rows != [header, *excerpts]:
            raise ValueError("incorrect excerpt, line number or byte range")
        return
    if mode == "summary":
        if multi:
            common = set.intersection(*(set(files) for files in expected))
            header += f"\nFiles containing all terms ({len(common)})"
            shared = [json.loads(row) for row in rows[header.count("\n") + 1 :]]
            if sorted(shared) != sorted(common):
                raise ValueError("wrong shared paths")
            if shared:
                rows = rows[: -len(shared)]
        if "\n".join(rows) != header:
            raise ValueError("incorrect summary")
        return
    if not text.startswith(header + "\n") and text != header:
        raise ValueError("wrong totals")
    found = [{} for _ in terms]
    seen = set()
    for row in rows[header.count("\n") + 1 :]:
        for path, fields in entries(row):
            if path in seen or not fields.strip():
                raise ValueError("duplicate or empty path")
            seen.add(path)
            for field in fields.split():
                prefix, values = field.split(":")
                i = int(prefix) - 1 if multi else 0
                if not 0 <= i < len(terms) or path in found[i] or not multi and prefix:
                    raise ValueError("invalid term")
                if mode == "counts":
                    found[i][path] = int(values)
                else:
                    hits = []
                    for part in values.split(","):
                        first, _, last = part.partition("-")
                        hits.extend(range(int(first), int(last or first) + 1))
                    found[i][path] = hits
    if mode == "counts":
        expected = [{p: len(v) for p, v in files.items()} for files in expected]
    if found != expected:
        raise ValueError("incorrect file or line evidence")


def measure(server, enc, language, terms, expected, mode, deps, excerpts=None):
    args = {"op": "locate", "language": language, "since": "page"}
    if len(terms) > 1:
        args["args"] = terms
    else:
        args["match"] = terms[0]
    name = "-".join(filter(None, ["deps" if deps else "", mode]))
    if mode == "columns":
        args["context"] = 12
    if name:
        args["name"] = name
    cost = 0
    text = ""
    for page in range(1, 101):
        response = server.call(args)
        cost += sum(token_counts(args, response, enc).values())
        tag, _, body = response.partition("\n")
        if tag.startswith("page:"):
            args["since"] = tag
            text += body
            continue
        if page > 1 and tag != "page end":
            raise ValueError("missing final page")
        text += body if tag == "page end" else response
        verify(text, terms, expected, mode, deps, excerpts)
        return cost, page
    raise ValueError("too many pages")


def run(binary, npm):
    enc = tiktoken.get_encoding("o200k_base")
    go = (
        Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
        / "src"
    )
    std = Path(sysconfig.get_path("stdlib"))
    roots = {
        "go": (go, "net", "cmd/go"),
        "py": (std, "asyncio", "unittest"),
        "js": (npm, "lib", "node_modules"),
    }
    rows = []
    with tempfile.TemporaryDirectory(prefix="ts-locate-") as tmp:
        for lang, (base, *paths) in roots.items():
            terms = TERMS[lang]
            for path in paths:
                root = base / path
                deps = path == "node_modules"
                references = []
                excerpts = []
                costs = []
                for term in terms:
                    raw = query(root, lang, term, "-n")
                    references.append(lines(raw))
                    excerpts.append(windows(raw, term))
                    costs.append(
                        {
                            "full": len(enc.encode_ordinary(raw)),
                            **{
                                label: len(
                                    enc.encode_ordinary(query(root, lang, term, flags))
                                )
                                for label, flags in (
                                    ("only", "-no"),
                                    ("rg_counts", "-c"),
                                )
                            },
                        }
                    )
                with closing(MCPServer(binary, root, tmp)) as server:
                    for indices in [[i] for i in range(len(terms))] + [
                        list(range(len(terms)))
                    ]:
                        fields = [terms[i] for i in indices]
                        expected = [references[i] for i in indices]
                        before = {
                            key: sum(costs[i][key] for i in indices) for key in costs[0]
                        }
                        row = dict(
                            path=path,
                            terms=fields,
                            matches=sum(len(h) for f in expected for h in f.values()),
                            **before,
                        )
                        for mode in ("", "counts", "summary"):
                            cost, pages = measure(
                                server, enc, lang, fields, expected, mode, deps
                            )
                            row[mode or "locations"] = {"tokens": cost, "pages": pages}
                        if len(fields) == 1:
                            spans = excerpts[indices[0]]
                            cost, pages = measure(
                                server,
                                enc,
                                lang,
                                fields,
                                expected,
                                "columns",
                                deps,
                                spans,
                            )
                            row["columns"] = {
                                "tokens": cost,
                                "pages": pages,
                                "windows": sum(r[0].isdigit() for r in spans),
                            }
                        rows.append(row)
    totals = {}
    for group, n in (("single", 1), ("batch", 8)):
        cases = [r for r in rows if len(r["terms"]) == n]
        for mode, key in (
            ("locations", "full"),
            ("columns", "full"),
            ("locations", "only"),
            ("counts", "rg_counts"),
            ("summary", "rg_counts"),
        ):
            if mode == "columns" and n > 1:
                continue
            totals[f"{group}_{mode}_vs_{key}"] = summary(
                [dict(r, tokensaver=r[mode]["tokens"]) for r in cases], key
            )
    return {"encoding": enc.name, "totals": totals, "rows": rows}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--npm", type=Path, default=Path("/usr/lib/node_modules/npm"))
    opts = parser.parse_args()
    print(json.dumps(run(opts.binary.resolve(), opts.npm.resolve()), indent=2))
