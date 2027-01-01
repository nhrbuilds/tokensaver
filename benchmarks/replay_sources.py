"""Digest of everything that decides what a replay returns for the complete cases."""

import hashlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

# The packages of benchmarks/replay; test_holdout_exhaustive.py checks them.
SOURCE_DIRS = (
    "benchmarks/replay",
    "internal/analyze",
    "internal/cache",
    "internal/condense",
    "internal/evidence",
    "internal/filters",
    "internal/guard",
    "internal/inspect",
    "internal/lazyre",
    "internal/proc",
    "internal/recall",
    "internal/run",
)

# The module files, and the cases with their decoders.
SOURCE_FILES = (
    "go.mod",
    "go.sum",
    "benchmarks/holdout.py",
    "benchmarks/holdout_exhaustive.py",
)


def digest(root=ROOT):
    """Hash names and contents. Tests and test fixtures do not affect a replay."""
    paths = [root / name for name in SOURCE_FILES]
    for name in SOURCE_DIRS:
        paths += [
            path
            for path in (root / name).rglob("*")
            if path.is_file()
            and "testdata" not in path.parts
            and "__pycache__" not in path.parts
            and not path.name.endswith("_test.go")
        ]
    total = hashlib.sha256()
    for path in sorted(paths, key=lambda p: p.relative_to(root).as_posix()):
        body = path.read_bytes().replace(b"\r\n", b"\n")
        name = path.relative_to(root).as_posix()
        total.update(f"{name}\0{len(body)}\0".encode() + body)
    return total.hexdigest()
