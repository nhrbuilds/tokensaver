"""Replay the frozen verbose suite and check facts independently of the renderer."""

import argparse
import gzip
import hashlib
import json
import os
import re
import subprocess
from collections import Counter
from pathlib import Path
from statistics import median

import tiktoken

ROOT = Path(__file__).resolve().parents[1]
CORPUS = ROOT / "benchmarks/verbose"
ENCODINGS = ("o200k_base", "cl100k_base")


def expand_cycles(text):
    """Decode v3 independently, including exact alignment and block periods."""
    if not text.endswith("\n"):
        raise ValueError("incomplete cycle stream")
    lines = iter(text[:-1].split("\n"))
    found = False
    for line in lines:
        if not line.startswith("[cycles "):
            yield line
            continue
        m = re.fullmatch(
            r"\[cycles ([1-9][0-9]{0,3}) × ([12]) lines, advance together\]", line
        )
        if not m or not 8 <= int(m[1]) <= 4096:
            raise ValueError("invalid cycle count")
        n, height = int(m[1]), int(m[2])
        block = [next(lines, None) for _ in range(height)]
        if any(
            s is None or len(s.encode()) > 4096 or s.startswith("[cycles ")
            for s in block
        ):
            raise ValueError("invalid cycle template")
        fields = re.split(r"⟨([^⟨⟩\n]+)⟩", "\n".join(block))
        if len(fields) > 33 or any("⟨" in s for s in fields[::2]):
            raise ValueError("bad column count")
        columns = []
        has_cycle = False
        for spec in fields[1::2]:
            core, sep, pad = spec.partition(" right ")
            if sep and not re.fullmatch(r"[2-9]|[12][0-9]|3[0-2]", pad):
                raise ValueError("bad alignment")
            if core.startswith("cycle "):
                period = core.split(" ")[1:]
                if not (
                    2 <= len(period) <= min(n // 2, 32)
                    and all(re.fullmatch(r"[0-9]{1,9}", v) for v in period)
                ):
                    raise ValueError("invalid cycle")
                values = [period[i % len(period)] for i in range(n)]
                has_cycle = True
            else:
                match = re.fullmatch(
                    r"([0-9]{1,9})\.\.([0-9]{1,9}) step ([+-][1-9][0-9]{0,8})", core
                )
                if not match:
                    raise ValueError("bad counter")
                start, last, step = match.groups()
                zeros = len(start) if start.startswith("0") else 0
                values = [
                    str(int(start) + i * int(step)).zfill(zeros) for i in range(n)
                ]
                if values[-1] != last:
                    raise ValueError("wrong endpoint")
            columns.append([v.rjust(int(pad or "0")) for v in values])
        if not has_cycle:
            raise ValueError("missing cycle")
        found = True
        for i in range(n):
            fields[1::2] = [col[i] for col in columns]
            yield from "".join(fields).split("\n")
    if not found:
        raise ValueError("missing cycle header")


def expand(text, *, tables=False):
    lines = iter(text.splitlines())
    for line in lines:
        if tables and line.startswith("[rows "):
            header = re.fullmatch(
                r"\[rows ([1-9][0-9]*), substitute columns left to right\]", line
            )
            if not header or not 6 <= int(header[1]) <= 20000:
                raise ValueError("bad column header")
            template = next(lines, "")
            width = template.count("⟨")
            if not 1 <= width <= 8:
                raise ValueError("bad template width")
            for _ in range(int(header[1])):
                restored = template
                fields = next(lines, "").split(" ")
                if len(fields) != width:
                    raise ValueError("missing column")
                for index, field in enumerate(fields, 1):
                    marker = f"⟨{index}⟩"
                    if (
                        not re.fullmatch(r"[A-Za-z0-9_]+", field)
                        or restored.count(marker) != 1
                        or not restored.startswith(marker, restored.find("⟨"))
                    ):
                        raise ValueError("ambiguous column")
                    restored = restored.replace(marker, field)
                yield restored
            continue
        m = re.fullmatch(
            r"\[repeat (\d+) × (\d+) lines(, ranges(?: \+1)? together)?\]", line
        )
        fragments = re.fullmatch(
            r"([+-])\[repeat (\d+) fragments joined(, ranges \+1 together)?\]", line
        )
        if fragments:
            sign, n, flag = fragments.groups()
            body = next(lines)
            expanded = expand(f"[repeat {n} × 1 lines{flag or ''}]\n{body}")
            yield sign + "".join(expanded)
            continue
        if not m:
            yield line
            continue
        count, width = map(int, m.groups()[:2])
        if not 4 <= count <= 100000 or not 1 <= width <= 16:
            raise ValueError("bad repeat")
        block = [next(lines) for _ in range(width)]
        stepped = m[3] == ", ranges together"
        field = re.compile(
            r"⟨([0-9]{1,10})\.\.([0-9]{1,10})(?: step ([+-][1-9][0-9]{0,8}))?⟩"
        )
        joined = "\n".join(block)
        matches = list(field.finditer(joined))
        if (
            bool(matches) != bool(m[3])
            or len(matches) > 32
            or len(matches) != joined.count("⟨")
        ):
            raise ValueError("invalid template")
        for match in matches:
            a, b, step = match.groups()
            if (
                bool(step) != stepped
                or int(a) + (count - 1) * int(step or 1) != int(b)
                or b != str(int(b)).zfill(len(a) if a.startswith("0") else 0)
            ):
                raise ValueError("incorrect endpoint")
        for i in range(count):

            def replace(match, i=i):
                a, _, step = match.groups()
                value = str(int(a) + i * int(step or 1))
                return value.zfill(len(a)) if a.startswith("0") else value

            for row in block:
                yield field.sub(replace, row)


def diagnostics(lines):
    facts = Counter()
    for line in lines:
        if "error:" not in line and "error TS" not in line:
            continue
        finding = re.fullmatch(
            r"\s*(.+?)(?::|\()(\d+)(?:-(\d+))?(?:[:,](\d+))?\)?: (error.*?)(?:  \(×(\d+)\) \[col (\d+)\])?",
            line,
        )
        if not finding:
            raise ValueError(line)
        path, first, last, col, msg, count, common = finding.groups()
        first, last = int(first), int(last or first)
        if last - first + 1 != int(count or 1) or last - first > 100000:
            raise ValueError("invalid diagnostic range")
        for n in range(first, last + 1):
            facts[path, n, int(common or col), msg] += 1
    return facts


def preserves(name, raw, view):
    if raw == view:
        return True
    lines = list(expand(view))
    if name.startswith("compiler"):
        if " | " in raw:
            return raw.splitlines() == lines
        facts = diagnostics(raw.splitlines())
        return bool(facts) and facts == diagnostics(lines)
    if (
        name.startswith(("logs", "diff"))
        or "unittest" in raw
        or "test_cart.Cart." in raw
    ):
        # Validate every line in the synthetic logs, generated hunks and unittest reports.
        return raw.splitlines() == lines
    if "TestCart" in raw:

        def details(text):
            return Counter(
                line.strip()
                for line in text.splitlines()
                if re.match(r"\s*(--- FAIL: |cart_test\.go:|FAIL\t)", line)
            )

        facts = details(raw)
        passed = len(re.findall(r"--- PASS: ", raw))
        failed = len(re.findall(r"--- FAIL: ", raw))
        return bool(
            facts
            and facts == details(view)
            and f"Go test: {passed} passed, {failed} failed" in view
        )
    if "test_invoice" in raw:

        def details(text):
            start = next(
                i for i, line in enumerate(text.splitlines()) if " FAILURES " in line
            )
            return [
                line
                for line in text.splitlines()[start:]
                if line.strip() and " short test summary info " not in line
            ]

        return (
            " FAILURES " in raw
            and " FAILURES " in view
            and details(raw) == details(view)
        )
    return False


def cases(suite):
    manifest = json.loads((CORPUS / "manifest.json").read_text())
    counts = Counter((c["name"].split("-")[0], c["split"]) for c in manifest)
    if (
        len(manifest) != 48
        or len({c["name"] for c in manifest}) != 48
        or any(
            counts[f, s] != n
            for f in ("compiler", "tests", "logs", "diff")
            for s, n in (("development", 4), ("validation", 8))
        )
    ):
        raise ValueError("incomplete suite")
    for c in manifest:
        if suite != "all" and suite != c["split"]:
            continue
        data = gzip.decompress((CORPUS / (c["name"] + ".gz")).read_bytes())
        if hashlib.sha256(data).hexdigest() != c["sha256"]:
            raise ValueError(c["name"])
        yield dict(c, raw=data.decode())


def measure(suite):
    if tiktoken.__version__ != "0.14.0":
        raise ValueError("install benchmarks/requirements.txt")
    enc = {k: tiktoken.get_encoding(k) for k in ENCODINGS}
    inputs = list(cases(suite))
    p = subprocess.run(
        ["go", "run", "./benchmarks/replay"],
        cwd=ROOT,
        check=True,
        env=dict(os.environ, TOKENSAVER_ANALYTICS="off"),
        text=True,
        input="".join(json.dumps(c) + "\n" for c in inputs),
        stdout=subprocess.PIPE,
    )
    for c, line in zip(inputs, p.stdout.splitlines(), strict=True):
        r = json.loads(line)
        raw = c["raw"]
        if c["argv"][0] == "go":
            raw = "".join(json.loads(x).get("Output", "") for x in raw.splitlines())
        if len(raw.encode()) != r["original"]:
            raise ValueError("baseline mismatch " + c["name"])
        view = shown = r["result"]
        if r["id"]:
            if r["recalled"] != hashlib.sha256(raw.encode()).hexdigest():
                raise ValueError("recall differs from baseline " + c["name"])
            # Normalize only the random suffix to make counts reproducible.
            suffix = f"\ntokensaver: exit {c['exit']}\n" if c["exit"] else "\n"
            if not shown.endswith("tokensaver recall " + r["id"] + suffix):
                raise ValueError("missing recall or exit status")
            shown = shown[: -(len(suffix) + 12)] + "a193bf724de0" + suffix
            view = shown.rsplit("\n… ", 1)[0]
        elif shown != raw:
            raise ValueError("unrecoverable change " + c["name"])
        ok = preserves(c["name"], raw, view)
        for key, tokenizer in enc.items():
            a, b = (len(tokenizer.encode_ordinary(s)) for s in (raw, shown))
            if a < 4000 and key == ENCODINGS[0]:
                raise ValueError("not verbose " + c["name"])
            yield {
                "name": c["name"],
                "split": c["split"],
                "encoding": key,
                "original": a,
                "returned": b,
                "savings": 1 - b / a,
                "verified": ok,
                "us": r["us"],
                "allocated": r["allocated"],
                "path": "guard"
                if r["guarded"]
                else "raw"
                if raw == shown
                else r["filter"],
            }


def report(rows):
    print(
        "| Split | Encoding | N | Original | Returned | Aggregate | Median | ≥50% | ≥80% | ≥90% | ≥95% | ≥99% | Verified |"
    )
    print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for split in ("development", "validation"):
        for encoding in ENCODINGS:
            group = [
                r for r in rows if r["split"] == split and r["encoding"] == encoding
            ]
            if not group:
                continue
            a, b = [sum(r[k] for r in group) for k in ("original", "returned")]
            hits = [
                sum(100 * r["returned"] <= (100 - n) * r["original"] for r in group)
                for n in (50, 80, 90, 95, 99)
            ]
            values = [
                split,
                encoding,
                len(group),
                a,
                b,
                f"{1 - b / a:.2%}",
                f"{median(r['savings'] for r in group):.2%}",
                *hits,
                sum(r["verified"] for r in group),
            ]
            print("| " + " | ".join(map(str, values)) + " |")
    print(
        "\n| Capture | Path | o200k reduction | cl100k reduction | Checks |\n|---|---|---:|---:|---|"
    )
    for a, b in zip(rows[::2], rows[1::2], strict=True):
        print(
            f"| {a['name']} | {a['path']} | {a['savings']:.2%} | {b['savings']:.2%} | {'pass' if a['verified'] else 'FAIL'} |"
        )


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument(
        "--suite", choices=["development", "validation", "all"], default="all"
    )
    p.add_argument("--format", choices=["json", "markdown"], default="markdown")
    args = p.parse_args()
    rows = list(measure(args.suite))
    if args.format == "json":
        print(json.dumps(rows, indent=2))
    else:
        report(rows)
    if not all(r["verified"] for r in rows):
        raise SystemExit("Evidence check failed")


if __name__ == "__main__":
    main()
