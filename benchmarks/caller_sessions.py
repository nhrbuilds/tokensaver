"""Single-file caller lookup with lean CLI controls. Only --run spends quota."""

import argparse
import json
import os
import subprocess
import sysconfig
import tempfile
from pathlib import Path

import repairs
import standalone

CASES = (
    ("codex", "strings/strings.go", "genSplit", "SplitN SplitAfterN Split SplitAfter"),
    ("claude", "shutil.py", "copystat", "copy2 _copytree"),
    ("codex", "textwrap.py", "TextWrapper", "wrap fill shorten"),
    (
        "claude",
        "strings/strings.go",
        "DecodeLastRuneInString",
        "LastIndexAny lastIndexFunc trimRightUnicode",
    ),
)


def trial(binary, index, prepared, live):
    agent, name, target, want = CASES[index]
    library = Path(sysconfig.get_path("stdlib"))
    if name.endswith(".go"):
        library = (
            Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
            / "src"
        )
    with tempfile.TemporaryDirectory(prefix="ts-caller-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        filename = Path(name).name
        path = root / filename
        path.write_bytes((library / name).read_bytes())
        digest = repairs.digest(root)
        question = (
            f"Which functions call `{target}` in {filename}? "
            "Count direct calls including package-qualified ones. Ignore comments, strings, "
            "definitions and longer names. Return only the caller names once each, "
            "in source order, separated by single spaces. Read only this file. No edits or network."
        )
        prompt = question
        if prepared:
            prompt = subprocess.check_output(
                [binary, "brief", "--auto", "--agent", agent, "--task", question],
                env={
                    "PATH": os.environ["PATH"],
                    "HOME": str(home),
                    "TOKENSAVER_ANALYTICS": "off",
                },
                text=True,
                cwd=root,
                timeout=20,
            )
            if (
                not prompt.endswith("\nTask\n" + question + "\n")
                or "with enclosing code" not in prompt
            ):
                raise ValueError("missing caller draft")
        row = {
            "case": index,
            "agent": agent,
            "model": repairs.MODELS[agent],
            "effort": "low",
            "fixture": digest,
            "prepared": prepared,
            "prompt_bytes": len(prompt.encode()),
        }
        if live:
            if prepared:
                result = standalone.call(agent, root, prompt, "read", "low")
            else:
                command = standalone.native_command(
                    agent, home, standalone.NATIVE_RULES
                )
                result = standalone.run_client(command, agent, root, prompt)
            if repairs.digest(root) != digest:
                raise ValueError("source changed")
            row.update(passed=result.pop("answer").strip() == want, **result)
        return row


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", required=True, type=Path)
    p.add_argument("--run", choices=["codex", "claude"])
    args = p.parse_args()
    for index, (agent, *_) in enumerate(CASES):
        if args.run and agent != args.run:
            continue
        for prepared in (index < 2, index >= 2):
            print(
                json.dumps(
                    trial(
                        args.binary.resolve(strict=True),
                        index,
                        prepared,
                        bool(args.run),
                    )
                ),
                flush=True,
            )
