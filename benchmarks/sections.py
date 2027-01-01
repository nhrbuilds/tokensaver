"""Offline benchmark for Markdown heading section lookup.

Usage: python benchmarks/sections.py --root /path/to/markdown --binary /path/to/tokensaver
Requires markdown-it-py and tiktoken==0.14.0. The selected source is copied to
an isolated temporary directory as guide.md before each local CLI invocation.
"""

import argparse
import hashlib
import json
import os
import subprocess
import tempfile
import unicodedata
from collections import Counter
from dataclasses import dataclass, replace
from pathlib import Path
from statistics import median

import tiktoken
from markdown_it import MarkdownIt

from cli_path import DEFAULT_BINARY

ENCODING = "o200k_base"
DEFAULT_LIMIT = 160
TIMEOUT_SECONDS = 15


@dataclass(frozen=True)
class Section:
    slug: str
    line_start: int
    line_end: int
    level: int
    ambiguous: bool = False
    path: tuple = ()
    qualified_anchor: str = ""


@dataclass(frozen=True)
class Query:
    path: Path
    digest: str
    section: Section
    task: str
    source: str
    anchor: str = ""
    qualified: bool = False


def normalize_heading(text):
    """Lowercase Unicode letters/digits, retaining spaces, hyphen, underscore."""
    mapped = []
    for char in text.lower():
        category = unicodedata.category(char)
        if (
            category.startswith("L")
            or category == "Nd"
            or char.isspace()
            or char in "-_"
        ):
            mapped.append(char)
        # Punctuation and symbols are dropped without creating separators.
    return "-".join("".join(mapped).split())


def headings(source):
    """Return document-level CommonMark headings and their full section ranges."""
    lines = source.splitlines()
    tokens = MarkdownIt("commonmark").parse(source)
    found = []
    ancestors = []
    for index, token in enumerate(tokens):
        if token.type != "heading_open" or token.level != 0 or not token.map:
            continue
        inline = tokens[index + 1]
        title = normalize_heading(inline.content if inline.type == "inline" else "")
        level = int(token.tag[1:])
        ancestors = [entry for entry in ancestors if entry[0] < level]
        path = tuple(entry[1] for entry in ancestors) + (title,)
        found.append((title, token.tag, token.map[0], token.map[1], path))
        ancestors.append((level, title))

    counts = {}
    for slug, _, _, _, _ in found:
        if slug:
            counts[slug] = counts.get(slug, 0) + 1

    # Resolve ends from the nearest following heading at the same or higher level.
    sections = []
    next_at_level = [len(lines)] * 7
    for slug, tag, start, _, path in reversed(found):
        level = int(tag[1:])
        end = min(next_at_level[1 : level + 1], default=len(lines))
        if slug:
            sections.append(
                Section(slug, start, end, level, ambiguous=counts[slug] > 1, path=path)
            )
        next_at_level[level] = start
        for deeper in range(level + 1, 7):
            next_at_level[deeper] = len(lines)
    sections.reverse()

    suffix_counts = Counter()
    for section in sections:
        for width in range(2, len(section.path) + 1):
            suffix = section.path[-width:]
            if all(suffix):
                suffix_counts[suffix] += 1
    resolved = []
    for section in sections:
        anchor = section.slug
        if section.ambiguous:
            for width in range(2, len(section.path) + 1):
                suffix = section.path[-width:]
                if all(suffix) and suffix_counts[suffix] == 1:
                    anchor = "/".join(suffix)
                    break
        resolved.append(replace(section, qualified_anchor=anchor))
    return resolved


def discover(root, limit=DEFAULT_LIMIT, qualified=False):
    """Build deterministic, evenly distributed heading queries from .md files."""
    root = Path(root).resolve()
    files = sorted(
        p
        for p in root.rglob("*.md")
        if p.is_file()
        and not p.is_symlink()
        and not any(part.startswith(".") for part in p.relative_to(root).parts)
    )
    candidates = []
    for path in files:
        source = path.read_text(encoding="utf-8")
        digest = hashlib.sha256(source.encode("utf-8")).hexdigest()
        for section in headings(source):
            anchor = section.qualified_anchor if qualified else section.slug
            candidates.append(
                Query(
                    path,
                    digest,
                    section,
                    f"Explain guide.md#{anchor}",
                    source,
                    anchor=anchor,
                    qualified=qualified and anchor != section.slug,
                )
            )
    if not candidates:
        raise ValueError(f"no top-level Markdown headings found under {root}")
    if limit < 1:
        raise ValueError("limit must be positive")
    if len(candidates) > limit:
        all_candidates = candidates
        n = limit
        # Midpoint sampling spans the sorted corpus and avoids endpoint bias.
        candidates = [
            all_candidates[(2 * i + 1) * len(all_candidates) // (2 * n)]
            for i in range(n)
        ]
    return candidates


def quote_body(draft, task):
    suffix = "\nTask\n" + task + "\n"
    if not draft.endswith(suffix):
        return None
    before = draft[: -len(suffix)]
    lines = before.splitlines()
    quoted = [line[2:] for line in lines if line.startswith("> ")]
    if not quoted:
        return None
    return "\n".join(quoted)


def usable(draft, task, expected, first, last):
    """Require the exact section label, line range, quoted body and task."""
    label = f'File "guide.md" (Markdown section, lines {first}-{last})\n'
    if label not in draft:
        return False
    body = quote_body(draft, task)
    if body is None:
        return False
    return body.rstrip("\n") == expected.rstrip("\n")


def classify_refusal(stderr):
    message = stderr.lower()
    if "sensitive data" in message or "sensitive" in message:
        return "sensitive"
    if "ambiguous markdown anchor" in message or "ambiguous" in message:
        return "ambiguous"
    if "not found" in message or "missing" in message:
        return "missing"
    if "budget" in message or "exceeds" in message:
        return "budget"
    return "other"


def run_one(query, binary, enc):
    task = query.task
    original = len(enc.encode_ordinary(query.source + "\nTask\n" + task + "\n"))
    expected_lines = query.source.splitlines()
    expected = "\n".join(
        expected_lines[query.section.line_start : query.section.line_end]
    )
    first, last = query.section.line_start + 1, query.section.line_end
    draft = ""
    kind = ""
    refusal = ""
    with tempfile.TemporaryDirectory(prefix="ts-sections-") as scratch:
        work = Path(scratch) / "input"
        home = Path(scratch) / "home"
        work.mkdir()
        home.mkdir()
        (work / "guide.md").write_text(query.source, encoding="utf-8")
        env = {
            "PATH": os.environ.get("PATH", ""),
            "HOME": str(home),
            "TOKENSAVER_ANALYTICS": "off",
        }
        try:
            result = subprocess.run(
                [str(binary), "brief", "--auto", "--task", task],
                cwd=work,
                env=env,
                capture_output=True,
                timeout=TIMEOUT_SECONDS,
                check=False,
            )
            draft = result.stdout.decode("utf-8", errors="replace")
            if result.returncode != 0:
                kind = "refusal"
                refusal = classify_refusal(
                    result.stderr.decode("utf-8", errors="replace")
                )
            elif not quote_body(draft, task):
                kind = "incomplete-output"
            elif not usable(draft, task, expected, first, last):
                kind = "incorrect-section"
            elif query.section.ambiguous and not query.qualified:
                kind = "ambiguous"
        except subprocess.TimeoutExpired as err:
            stdout = err.stdout or b""
            draft = (
                stdout.decode("utf-8", errors="replace")
                if isinstance(stdout, bytes)
                else stdout
            )
            kind = "timeout"
        except OSError:
            kind = "command-error"
    ok = not kind
    draft_tokens = len(enc.encode_ordinary(draft)) if draft else 0
    returned = draft_tokens if ok else original + draft_tokens
    return {
        "original": original,
        "returned": returned,
        "ok": ok,
        "error": kind,
        "refusal": refusal,
        "qualified": query.qualified,
    }


def benchmark(root, binary, limit=DEFAULT_LIMIT, qualified=False):
    enc = tiktoken.get_encoding(ENCODING)
    queries = discover(root, limit, qualified=qualified)
    rows = []
    for query in queries:
        result = run_one(query, Path(binary).resolve(), enc)
        rows.append((query, result))
    original = sum(r["original"] for _, r in rows)
    returned = sum(r["returned"] for _, r in rows)
    savings = [1 - r["returned"] / r["original"] for _, r in rows]
    errors = {}
    refusals = {
        name: 0 for name in ("budget", "sensitive", "ambiguous", "missing", "other")
    }
    for _, result in rows:
        if result["error"]:
            errors[result["error"]] = errors.get(result["error"], 0) + 1
        if result["refusal"]:
            refusals[result["refusal"]] += 1
    return {
        "queries": len(rows),
        "files": len({q.path for q, _ in rows}),
        "sha256": hashlib.sha256(
            "".join(q.digest for q, _ in rows).encode()
        ).hexdigest(),
        "original": original,
        "returned": returned,
        "aggregate_savings": 1 - returned / original if original else 0,
        "median_savings": median(savings) if savings else 0,
        "usable": sum(r["ok"] for _, r in rows),
        "correct": sum(r["ok"] for _, r in rows),
        "smaller_correct": sum(
            r["ok"] and r["returned"] < r["original"] for _, r in rows
        ),
        "saved_90": sum(
            r["ok"] and 10 * r["returned"] <= r["original"] for _, r in rows
        ),
        "qualified": sum(r["qualified"] for _, r in rows),
        "ambiguous": sum(q.section.ambiguous for q, _ in rows),
        "errors": errors,
        "refusals": refusals,
    }


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--root",
        type=Path,
        required=True,
        help="local directory containing public Markdown docs",
    )
    parser.add_argument(
        "--binary",
        type=Path,
        default=DEFAULT_BINARY,
        help="local Tokensaver executable",
    )
    parser.add_argument("--limit", type=int, default=DEFAULT_LIMIT)
    parser.add_argument(
        "--qualified",
        action="store_true",
        help="use shortest unique ancestor suffixes for duplicate headings",
    )
    parser.add_argument("--json", action="store_true", help="print the report as JSON")
    args = parser.parse_args(argv)
    if tiktoken.__version__ != "0.14.0":
        parser.error("install tiktoken==0.14.0")
    report = benchmark(args.root, args.binary, args.limit, qualified=args.qualified)
    if args.json:
        print(json.dumps(report, sort_keys=True, indent=2))
    else:
        print(f"Corpus SHA-256: {report['sha256']}")
        print(f"Queries: {report['queries']} across {report['files']} Markdown files")
        print(f"Qualified prompts: {report['qualified']}")
        print(f"Encoding: {ENCODING}")
        print(f"Prompt tokens: {report['original']}")
        print(f"Returned tokens: {report['returned']}")
        print(f"Aggregate savings: {report['aggregate_savings']:.2%}")
        print(f"Median per-query savings: {report['median_savings']:.2%}")
        print(
            f"Correct: {report['correct']}; smaller and correct: "
            f"{report['smaller_correct']}; at least 90% saved: {report['saved_90']}"
        )
        print(f"Ambiguous headings: {report['ambiguous']}")
        print(
            "Refusals: " + ", ".join(f"{k}={v}" for k, v in report["refusals"].items())
        )
        print(
            "Other errors: "
            + (
                ", ".join(f"{k}={v}" for k, v in sorted(report["errors"].items()))
                or "none"
            )
        )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
