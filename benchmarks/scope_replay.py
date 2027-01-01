"""Offline refs --source coverage and prompt-input replay, one literal per query.

Use pinned regular internal Go production files, default CLI limits, and
evenly spaced ranks among sorted distinct AST function names (140) and
literal error-message prefixes (60). Selection never inspects tool results.

Charge the same question to all arms. Full reads count the raw contents of
every matching file once. The second baseline charges actual default refs
output plus just the missing function lines in contiguous runs. This grants
perfect range discovery and excludes already visible hits, extra context
outside functions, labels and tool overhead. Also report the cost of filling
all missing lines including outside context. Each refusal or incorrect result
costs its returned text plus the entire full-read fallback. With --retry,
count the diagnostic and retry arguments in both arms, raising limits only
to the exact reported size. No model calls.
"""

import argparse
import json
import os
import re
import subprocess
import tempfile
from bisect import bisect_right
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import source_questions as src
import symbol_questions
import tiktoken


def sample(files, targets):
    names = {name for _, name in targets}
    messages = set()
    for text in files.values():
        for literal in re.findall(
            r'(?:errors\.New|fmt\.Errorf)\("([^"\\%\n]{6,72})', text
        ):
            literal = literal.strip()
            if len(literal) >= 6 and literal not in names:
                messages.add(literal)
    for kind, pool, count in [("function", names, 140), ("error", messages, 60)]:
        ordered = sorted(pool)
        size = min(count, len(pool))
        for i in range(size):
            yield kind, ordered[(2 * i + 1) * len(pool) // (2 * size)]


def index(files, targets):
    """Convert byte spans from the Go AST oracle to physical source lines."""
    spans = defaultdict(list)
    for (path, _), ranges in targets.items():
        spans[path].extend(ranges)
    result = {}
    for path, text in files.items():
        raw = text.encode()
        starts = [0, *(m.end() for m in re.finditer(b"\n", raw) if m.end() < len(raw))]
        functions = []
        for start, end in sorted(spans[path]):
            first = bisect_right(starts, start)
            last = bisect_right(starts, end - 1)
            functions.append((start, end, first, last))
        result[path] = raw, starts, functions
    return result


def oracle(indexed, literal):
    """Test every byte occurrence, including multiple scopes on one line."""
    hits, functions, context = set(), set(), set()
    word = literal.encode()
    for path, (raw, starts, declarations) in indexed.items():
        pos = raw.find(word)
        while pos >= 0:
            n = bisect_right(starts, pos)
            hits.add((path, n))
            for start, end, first, last in declarations:
                if start <= pos and pos + len(word) <= end:
                    functions.update((path, i) for i in range(first, last + 1))
                    break
            else:
                context.update(
                    (path, i) for i in range(max(1, n - 2), min(len(starts), n + 2) + 1)
                )
            pos = raw.find(word, pos + 1)
    if not hits:
        raise ValueError("literal missing from corpus")
    return hits, functions, functions | context


def blocks(lines, points):
    """Yield the raw union once per contiguous run in Go directory-walk order."""
    by_path = defaultdict(list)
    for path, n in points:
        by_path[path].append(n)
    for path in sorted(by_path, key=lambda p: p.split("/")):
        numbers = sorted(by_path[path])
        first = previous = numbers[0]
        for n in numbers[1:]:
            if n != previous + 1:
                yield path, first, previous, "".join(lines[path][first - 1 : previous])
                first = n
            previous = n
        yield path, first, previous, "".join(lines[path][first - 1 : previous])


def expected_source(lines, required):
    return "".join(
        f'"{path}":{first}-{last}\n' + body.removesuffix("\n") + "\n"
        for path, first, last, body in blocks(lines, required)
    )


def verify_refs(text, lines, hits):
    try:
        actual = symbol_questions.evidence(
            "\n".join("> " + line for line in text.split("\n")[:-1])
        )
    except (IndexError, ValueError):
        return False
    return text.endswith("\n") and actual == {
        (path, n): lines[path][n - 1].removesuffix("\n") for path, n in hits
    }


def measure(binary, root, files, targets, enc, retry=False):
    indexed = index(files, targets)
    lines = {p: text.splitlines(keepends=True) for p, text in files.items()}

    def tokens(text):
        return len(enc.encode_ordinary(text))

    def invoke(word, source):
        args = [str(binary), "refs"]
        if source:
            args.append("--source")
        overhead = 0
        extra = []
        arm = "source" if source else "refs"
        while True:
            result = subprocess.run(
                [*args, *extra, "--lang", "go", "--", word],
                cwd=root,
                env={
                    "PATH": os.environ["PATH"],
                    "HOME": str(root),
                    "TOKENSAVER_ANALYTICS": "off",
                },
                capture_output=True,
                timeout=30,
                check=False,
            )
            if not result.returncode:
                return 0, result.stdout.decode(), overhead
            if result.stdout:
                raise ValueError("partial output on refusal")
            error = result.stderr.decode()
            overhead += tokens(error)
            hint = re.search(r"\(need ([0-9]+) chars, ([0-9]+) lines\)$", error)
            if not retry or not hint or extra:
                return result.returncode, "", overhead
            if not (0 < int(hint[1]) <= 262144 and 0 < int(hint[2]) <= 10000):
                raise ValueError("invalid retry size")
            extra = ["--max-chars", hint[1], "--max-lines", hint[2]]
            overhead += tokens(
                " ".join([*args[1:], *extra, "--lang", "go", "--", word])
            )
            totals[arm + "_retries"] += 1

    sizes = {path: tokens(data) for path, data in files.items()}
    totals = Counter(files=len(files), declarations=sum(map(len, targets.values())))
    savings = defaultdict(list)
    failures = []
    for kind, word in sample(files, targets):
        hits, bodies, required = oracle(indexed, word)
        question = tokens(
            f"Explain every occurrence of `{word}` and the containing functions."
        )
        full = question + sum(sizes[path] for path in {p for p, _ in hits})
        totals["questions"] += 1
        totals[kind + "_questions"] += 1
        totals["literal_lines"] += len(hits)
        totals["required_lines"] += len(required)
        totals["full_tokens"] += full
        code, draft, overhead = invoke(word, True)
        cost = tokens(draft) + overhead
        totals["source_diagnostic_and_retry_tokens"] += overhead
        totals["source_reply_tokens"] += cost
        if code or draft != expected_source(lines, required):
            reason = "source_refused" if code else "source_incomplete"
            totals[reason] += 1
            failures.append([word, reason])
            totals["source_fallback_tokens"] += full
            cost += full
        else:
            totals["source_verified"] += 1
            cost += question
        totals["source_tokens"] += cost

        code, reply, overhead = invoke(word, False)
        ordinary = tokens(reply) + overhead
        totals["refs_diagnostic_and_retry_tokens"] += overhead
        totals["refs_reply_tokens"] += ordinary
        if code or not verify_refs(reply, lines, hits):
            reason = "refs_refused" if code else "refs_incomplete"
            totals[reason] += 1
            failures.append([word, reason])
            totals["refs_fallback_tokens"] += full
            baseline = same = ordinary + full
        else:
            totals["refs_verified"] += 1

            def missing(points, hits=hits):
                return sum(tokens(body) for *_, body in blocks(lines, points - hits))

            followup = missing(bodies)
            totals["missing_function_tokens"] += followup
            baseline = question + ordinary + followup
            same = question + ordinary + missing(required)
        for arm, before in [
            ("full", full),
            ("refs_plus_functions", baseline),
            ("refs_plus_context", same),
        ]:
            if arm != "full":
                totals[arm + "_tokens"] += before
            savings[arm].append(1 - cost / before)

    for arm, rates in savings.items():
        totals[arm + "_median_percent"] = round(100 * median(rates), 2)
        totals[arm + "_smaller"] = sum(r > 0 for r in rates)
        totals[arm + "_at_least_90"] = sum(r >= 0.9 for r in rates)
        totals[arm + "_saved_percent"] = round(
            100 * (1 - totals["source_tokens"] / totals[arm + "_tokens"]), 2
        )
    for arm in ("source", "refs"):
        for field in ("refused", "incomplete", "fallback_tokens"):
            totals.setdefault(arm + "_" + field, 0)
    return {**totals, "failures": failures}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--rev", default=src.REV)
    parser.add_argument(
        "--retry",
        action="store_true",
        help="retry once at the exact size in the CLI error",
    )
    args = parser.parse_args()
    encoding = tiktoken.get_encoding("o200k_base")
    with tempfile.TemporaryDirectory(prefix="ts-scopes-") as tmp:
        root = Path(tmp)
        src.materialize(root, args.rev)
        files = {
            p.relative_to(root).as_posix(): p.read_bytes().decode()
            for p in sorted(root.rglob("*.go"))
        }
        report = measure(
            args.binary.resolve(),
            root,
            files,
            src.queries(root),
            encoding,
            retry=args.retry,
        )
        print(
            json.dumps(
                {
                    "revision": args.rev,
                    "encoding": "o200k_base",
                    "retry": args.retry,
                    **report,
                },
                indent=2,
            )
        )
