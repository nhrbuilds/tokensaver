"""Require versioned notices for linked modules and credits for bundled icons."""

import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def verify_modules(binary):
    metadata = subprocess.check_output(["go", "version", "-m", binary], text=True)
    records = [
        line.split()
        for line in metadata.splitlines()
        if line.startswith("\t") and line.strip()
    ]
    desktop = ["path", "tokensaver/desktop"] in records
    notices = (ROOT / "THIRD_PARTY_NOTICES.md").read_text(encoding="utf-8")
    if desktop:
        notices += (ROOT / "desktop/THIRD_PARTY.txt").read_text(encoding="utf-8")
    lines = notices.replace("`", "").splitlines()
    modules = set()
    for fields in records:
        if fields[0] == "=>" and fields[1] != "..":
            sys.exit(f"Review replaced dependency in {binary}: {fields[1]}")
        if fields[0] != "dep" or fields[1] == "tokensaver":
            continue
        name, version = fields[1:3]
        if not any(
            name in line and version in line.replace("]", " ").split() for line in lines
        ):
            sys.exit(f"Missing notice for {name} {version} in {binary}")
        modules.add(name)
    if not modules:
        sys.exit(f"No module information in {binary}")
    print(f"{binary}: found versioned notices for {len(modules)} dependencies.")


if __name__ == "__main__":
    if len(sys.argv) == 1:
        sys.exit("Provide a built TokenSaver CLI or desktop executable")
    for path in sys.argv[1:]:
        verify_modules(path)
    credits = (ROOT / "desktop/NOTICE.md").read_text(encoding="utf-8")
    for icon in (ROOT / "desktop/ui/brands").iterdir():
        if icon.is_file() and f"`ui/brands/{icon.name}`" not in credits:
            sys.exit(f"Missing icon credit for {icon.name}")
