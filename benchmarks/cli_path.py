"""Location of the local CLI produced by make build or the Go quick start."""

import os
from pathlib import Path

DEFAULT_BINARY = Path(__file__).resolve().parents[1] / "build" / (
    "tokensaver.exe" if os.name == "nt" else "tokensaver"
)
