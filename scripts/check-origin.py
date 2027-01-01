"""Check tracked examples and source strings against the retired filter digests.

Only exact matches are reported. This is a regression guard, not an
authorship test. Go tests separately check the decoded filter catalog.
"""

import hashlib
import json
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
RETIRED = ROOT / "internal/filters/testdata/retired.sha256"
SUFFIXES = {
    ".go",
    ".js",
    ".py",
    ".sh",
    ".ps1",
    ".md",
    ".toml",
    ".json",
    ".out",
    ".log",
    ".txt",
    ".html",
}
QUOTED = re.compile(r"""`([^`]+)`|"((?:[^"\\\n]|\\.)+)"|'([^'\n]+)'""")


def samples(text):
    yield text
    yield from text.splitlines()
    for match in QUOTED.finditer(text):
        raw, escaped, literal = match.groups()
        if escaped is None:
            yield raw or literal
            continue
        yield escaped
        if "\\" in escaped:
            try:
                yield json.loads(match[0])
            except ValueError:
                pass  # Language-specific escapes are still checked verbatim.


def main():
    retired = set(RETIRED.read_text().split())
    if not retired:
        sys.exit("Missing retired filter digests")
    paths = subprocess.check_output(
        ["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"],
        cwd=ROOT,
    )
    problems = []
    count = 0
    for name in paths.decode().split("\0"):
        path = ROOT / name
        if path.suffix not in SUFFIXES or path.is_symlink() or not path.is_file():
            continue
        count += 1
        for value in samples(path.read_text(errors="replace")):
            if (
                hashlib.sha256(value.encode(errors="surrogatepass")).hexdigest()
                in retired
            ):
                problems.append(name)
                break
    if problems:
        sys.exit(
            "Retired filter text found. Review the following files:\n"
            + "\n".join(problems)
        )
    print(f"Checked {count} text files against {len(retired)} retired digests.")


if __name__ == "__main__":
    main()
