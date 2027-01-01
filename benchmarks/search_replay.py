"""Run numbered source searches against installed public trees. No model calls."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import sysconfig
import tempfile
from pathlib import Path
from statistics import median

import tiktoken

HEADER = "[matches by file, line numbers before colon]\n"
HINT = re.compile(
    r"… (\d+) (matches|bytes cut|more lines): tokensaver recall ([0-9a-f]{12})\n\Z"
)
TERMS = {
    "go": [
        "if err != nil {",
        "return err",
        "errors.New(",
        "context.Context",
        "func Test",
        "TODO",
        "strings.",
        "panic(",
    ],
    "py": [
        "raise ValueError(",
        "return None",
        "except ",
        "import os",
        "def __init__",
        "logger.",
        "warnings.warn(",
        "return False",
    ],
    "js": [
        "throw ",
        "new Error(",
        "module.exports",
        "async ",
        "Promise.all(",
        "process.env",
        "require(",
        "return null",
    ],
}


def expand(view):
    """Rebuild file:number:text records without the Go decoder."""
    if not view.startswith(HEADER) or not view.endswith("\n"):
        raise ValueError("missing search header or terminator")
    path = None
    matches = []
    need = False
    for line in view.removeprefix(HEADER)[:-1].split("\n"):
        nums, sep, text = line.partition(":")
        if not sep:
            if need or not line:
                raise ValueError("empty file group")
            path = line
            need = True
            continue
        if not path or not re.fullmatch(r"[1-9][0-9]*(?:,[1-9][0-9]*)*", nums):
            raise ValueError("invalid search row")
        matches.extend(f"{path}:{n}:{text}\n" for n in nums.split(","))
        need = False
    if not matches or need:
        raise ValueError("missing matches")
    return "".join(matches)


def summary(rows, key):
    baseline = sum(r[key] for r in rows)
    result = sum(r["tokensaver"] for r in rows)
    ratios = [r["tokensaver"] / r[key] for r in rows if r[key]]
    return {
        "queries": len(rows),
        "matches": sum(r["matches"] for r in rows),
        "before": baseline,
        "after": result,
        "saved_percent": round(100 * (1 - result / baseline), 2),
        "median_saved_percent": round(100 * (1 - median(ratios)), 2),
        "smaller": sum(r["tokensaver"] < r[key] for r in rows),
        "larger": sum(r["tokensaver"] > r[key] for r in rows),
        "saved_90": sum(r[key] > 0 and 10 * r["tokensaver"] <= r[key] for r in rows),
    }


def run(binary, npm, previous=None):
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
    with tempfile.TemporaryDirectory(prefix="ts-search-") as tmp:
        env = {
            "PATH": os.environ["PATH"],
            "HOME": tmp,
            "TOKENSAVER_ANALYTICS": "off",
            "LC_ALL": "C",
        }

        def query(root, cmd):
            proc = subprocess.run(
                cmd, cwd=root, env=env, capture_output=True, check=False, timeout=40
            )
            if (
                proc.stderr
                or proc.returncode not in (0, 1)
                or (proc.returncode == 1) != (proc.stdout == b"")
            ):
                raise RuntimeError("unexpected search status or diagnostic")
            return proc.stdout.decode()

        def tokens(text):
            # Recall IDs are random. Price the same fixed-width example in each run.
            m = HINT.search(text)
            if m:
                text = text[: m.start(3)] + "012345abcdef\n"
            return len(enc.encode_ordinary(text))

        for arm, index in (("pilot", 1), ("additional", 2)):
            for lang, terms in TERMS.items():
                root = roots[lang][0]
                path = roots[lang][index]
                if not (root / path).is_dir():
                    raise ValueError("missing " + path)
                for term in terms:
                    args = [
                        "--no-config",
                        "--sort",
                        "path",
                        "--color=never",
                        "-n",
                        "-F",
                        "--glob",
                        "*." + lang,
                        "--",
                        term,
                        path,
                    ]
                    cmd = ["rg", *args]
                    raw = query(root, cmd)
                    heading = query(root, ["rg", "--heading", *args])
                    result = query(root, [binary, "run", *cmd])
                    if raw != result:
                        m = HINT.search(result)
                        if (
                            not m
                            or m[2] != "matches"
                            or int(m[1]) != raw.count("\n")
                            or expand(result[: m.start()]) != raw
                        ):
                            raise ValueError(
                                f"modified search results for {path} {term}"
                            )
                    row = {
                        "set": arm,
                        "path": path,
                        "pattern": term,
                        "matches": raw.count("\n"),
                        "sha256": hashlib.sha256(raw.encode()).hexdigest(),
                        "rg": tokens(raw),
                        "heading": tokens(heading),
                        "tokensaver": tokens(result),
                    }
                    if previous:
                        row["previous"] = tokens(query(root, [previous, "run", *cmd]))
                    rows.append(row)
    comparisons = ["rg", "heading"] + (["previous"] if previous else [])
    return {
        "encoding": "o200k_base",
        "totals": {key: summary(rows, key) for key in comparisons},
        "sets": {
            arm: summary([r for r in rows if r["set"] == arm], "rg")
            for arm in ("pilot", "additional")
        },
        "rows": rows,
    }


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--previous", type=Path)
    p.add_argument("--npm", type=Path, default=Path("/usr/lib/node_modules/npm"))
    args = p.parse_args()
    print(
        json.dumps(
            run(
                args.binary.resolve(strict=True),
                args.npm.resolve(strict=True),
                args.previous.resolve(strict=True) if args.previous else None,
            ),
            indent=2,
        )
    )
