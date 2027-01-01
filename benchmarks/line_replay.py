"""Offline patch --match replay on pinned production Go source.

Select identifiers occurring in at least two files as tokens. Include every
case-sensitive substring occurrence, even inside longer words, strings and
comments. Keep every target and every matching line within the 16-file and
64-edit protocol limits. Take evenly spaced ranks after sorting by matching
line count, file count and literal, without consulting the binary.

The baseline is the task and raw target files, tokenized separately. Charge
the full baseline for each refusal, incomplete prompt or incorrect diff, in
addition to any prompt already returned. Count prompt input only. Synthetic
replies exercise exact rendering locally and are never applied to disk.
"""

import argparse
import json
import os
import re
import subprocess
import tempfile
from collections import Counter
from pathlib import Path
from statistics import median

from cli_path import DEFAULT_BINARY
import source_questions as src
import tiktoken


def candidates(files):
    counts = Counter()
    for text in files.values():
        counts.update(set(re.findall(r"\b[A-Za-z_][A-Za-z0-9_]{4,}\b", text)))
    choices = []
    for word, count in counts.items():
        if not 2 <= count <= 16:
            continue
        paths = sorted(path for path, text in files.items() if word in text)
        if len(paths) > 16:
            continue
        hits = sum(word in line for p in paths for line in files[p].split("\n"))
        if hits <= 64:
            choices.append((hits, len(paths), word, paths))
    return sorted(choices)


def sample(files, choices, limit=180):
    size = min(limit, len(choices))
    for i in range(size):
        rank = (2 * i + 1) * len(choices) // (2 * size)
        _, _, word, paths = choices[rank]
        yield word, {p: files[p] for p in paths}


def selection(word, targets):
    """Build the exact expected evidence and original-coordinate reply."""
    sections, edits = [], []
    for target, (path, text) in enumerate(targets.items(), 1):
        lines = text.splitlines()
        required = set()
        for n, line in enumerate(lines, 1):
            if word in line:
                edits.append([target, n, [line.replace(word, word + "V2")]])
                required.update(range(max(1, n - 2), min(len(lines), n + 2) + 1))
        if not required:
            raise ValueError("unexpected target without a match")
        if len(text.encode()) <= 512 and len(lines) <= 12:
            required.update(range(1, len(lines) + 1))
        rows = [f"Target {target} {json.dumps(path)}"]
        omitted = False
        for n, line in enumerate(lines, 1):
            if n in required:
                kind = "L" if word in line else "C"
                rows.append(f"{kind}{n}|{line}")
            elif not omitted:
                rows.append("...")
            omitted = n not in required
        sections.append("\n".join(rows))
    return "\n\n".join(sections), edits


def check_prompt(prompt, task, evidence):
    head, found, tail = prompt.partition("\nTask\n")
    if not found or not tail.startswith(task + "\n\n"):
        raise ValueError("missing or altered task")
    _, found, shown = head.partition("\n\n")
    if not found or shown != evidence + "\n":
        raise ValueError("incorrect source, line numbers, targets or context")
    match = re.search(r'\["([0-9a-f]{20})",', tail)
    if not match:
        raise ValueError("missing base")
    return match[1]


def check_diff(diff, targets, word):
    """Check original and replacement sides of every hunk by line number.

    The synthetic edit is line-count preserving. Expect matching coordinates,
    the original text on the left and the independently replaced file on the
    right. Require every matching line to be deleted and reinserted.
    """
    rows = iter(diff.split("\n"))
    row = next(rows)
    for path, source in targets.items():
        if row != "--- a/" + path or next(rows, None) != "+++ b/" + path:
            raise ValueError("wrong target")
        before = source.splitlines(keepends=True)
        after = source.replace(word, word + "V2").splitlines(keepends=True)
        terminated = source.endswith("\n")
        changed = {n for n, line in enumerate(before, 1) if line != after[n - 1]}
        removed, added = set(), set()
        previous = 0
        row = next(rows, None)
        while row and row.startswith("@@"):
            match = re.fullmatch(r"@@ -(\d+),(\d+) \+(\d+),(\d+) @@", row)
            if not match:
                raise ValueError("bad hunk")
            start, count, new_start, new_count = map(int, match.groups())
            end = start + count - 1
            if not (previous < start <= end <= len(before)) or (start, count) != (
                new_start,
                new_count,
            ):
                raise ValueError("bad hunk coordinates")
            left = right = start
            while left <= end or right <= end:
                row = next(rows, "")
                if not row or row[0] not in " +-":
                    raise ValueError("truncated diff")
                final = left == len(before) if row[0] != "+" else right == len(after)
                if final and not terminated:
                    if next(rows, None) != r"\ No newline at end of file":
                        raise ValueError("missing EOF marker")
                else:
                    row += "\n"
                if row[0] != "+":
                    if left > end or row[1:] != before[left - 1]:
                        raise ValueError("incorrect original")
                    if row[0] == "-":
                        removed.add(left)
                    left += 1
                if row[0] != "-":
                    if right > end or row[1:] != after[right - 1]:
                        raise ValueError("incorrect replacement")
                    if row[0] == "+":
                        added.add(right)
                    right += 1
            previous = end
            row = next(rows, None)
        if removed != changed or added != changed:
            raise ValueError("missing or extra edits")
    if row != "" or next(rows, None) is not None:
        raise ValueError("unexpected diff tail")


def measure(binary, root, files, enc, limit=180, grep=False):
    choices = candidates(files)
    report = Counter(files=len(files), eligible=len(choices))
    misses = []
    savings = []
    sizes = {p: len(enc.encode_ordinary(text)) for p, text in files.items()}
    for word, targets in sample(
        files, choices, len(choices) if limit is None else limit
    ):
        task = f"Replace every literal `{word}` with `{word}V2` in all targets, preserving everything else."
        evidence, edits = selection(word, targets)
        question = len(enc.encode_ordinary(task))
        baseline = question + sum(sizes[p] for p in targets)
        if grep:
            # Same targets, radius and question. This measures only search
            # output, without a reply format or a model/tool round trip.
            matches = subprocess.check_output(
                ["grep", "-FnH", "-C", "2", "--", word, *targets],
                cwd=root,
                env={"PATH": os.environ["PATH"], "LC_ALL": "C"},
                timeout=10,
            ).decode()
            search = question + len(enc.encode_ordinary(matches))
            report["grep_tokens"] += search
        report["cases"] += 1
        report["targets"] += len(targets)
        report["matching_lines"] += len(edits)
        report["occurrences"] += sum(text.count(word) for text in targets.values())
        report["full_tokens"] += baseline

        def invoke(operation, *args, reply="", word=word, targets=targets):
            result = subprocess.run(
                [str(binary), "patch", operation, "--match", word, *args, *targets],
                cwd=root,
                env={
                    "PATH": os.environ["PATH"],
                    "HOME": str(root),
                    "TOKENSAVER_ANALYTICS": "off",
                },
                input=reply.encode(),
                capture_output=True,
                timeout=30,
                check=False,
            )
            if result.returncode and result.stdout:
                raise ValueError("partial result on refusal")
            result.stdout = result.stdout.decode()
            result.stderr = result.stderr.decode()
            return result

        prompt = invoke("prompt", "--task", task)
        cost = len(enc.encode_ordinary(prompt.stdout))
        report["prompt_tokens"] += cost
        if prompt.returncode:
            status = (
                "budget_refused"
                if "budget" in prompt.stderr.lower()
                else "other_refused"
            )
        else:
            try:
                base = check_prompt(prompt.stdout, task, evidence)
            except ValueError:
                status = "incomplete_evidence"
            else:
                report["verified_prompts"] += 1
                reply = json.dumps([base, *edits])
                diff = invoke("diff", reply=reply)
                if diff.returncode:
                    status = "diff_refused"
                else:
                    try:
                        check_diff(diff.stdout, targets, word)
                    except ValueError:
                        status = "incorrect_diff"
                    else:
                        report["verified_diffs"] += 1
                        report["verified_edits"] += len(edits)
                        if grep:
                            report["smaller_than_grep"] += cost < search
                        report["smaller"] += cost < baseline
                        report["at_least_90"] += 10 * cost <= baseline
                        savings.append(1 - cost / baseline)
                        continue
        report[status] += 1
        if grep:
            report["grep_fallback_tokens"] += search
        report["fallback_tokens"] += baseline
        misses.append([word, status])
        savings.append(-cost / baseline)
    if not report["cases"]:
        raise ValueError("no eligible literals")
    total = report["prompt_tokens"] + report["fallback_tokens"]
    if grep:
        with_search = report["prompt_tokens"] + report["grep_fallback_tokens"]
        report["tokens_with_grep_fallback"] = with_search
        report["saved_vs_grep_percent"] = round(
            100 * (1 - with_search / report["grep_tokens"]), 2
        )
    return {
        **report,
        "incomplete_evidence": report["incomplete_evidence"],
        "incorrect_diff": report["incorrect_diff"],
        "misses": misses,
        "tokens_including_fallbacks": total,
        "median_percent_including_fallbacks": round(100 * median(savings), 2),
        "saved_percent": round(100 * (1 - total / report["full_tokens"]), 2),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--rev", default=src.REV)
    parser.add_argument("--all", action="store_true", help="run every eligible literal")
    parser.add_argument(
        "--grep", action="store_true", help="also measure grep -FnH -C 2"
    )
    args = parser.parse_args()
    enc = tiktoken.get_encoding("o200k_base")
    with tempfile.TemporaryDirectory(prefix="ts-lines-") as tmp:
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
            enc,
            limit=None if args.all else 180,
            grep=args.grep,
        )
        print(
            json.dumps(
                {"revision": args.rev, "encoding": "o200k_base", **report}, indent=2
            )
        )
