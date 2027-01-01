"""Read-only comparisons on public docs and package metadata. Models require --run."""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import edits
import repairs
import sessions


def cases(npm):
    goroot, modules = subprocess.check_output(
        ["go", "env", "GOROOT", "GOMODCACHE"], text=True
    ).splitlines()
    package = npm / "package.json"
    manifest = json.loads(package.read_text())
    return (
        (
            "abi",
            "codex",
            Path(goroot) / "src/cmd/compile/abi-internal.md",
            "In abi-internal.md#arm64-architecture/flags what FPCR bit numbers correspond to DN, FZ and IDE, in that order?",
            "25 24 15",
        ),
        (
            "manifest",
            "claude",
            package,
            "What are version and engines.node in package.json? Keep the version range exactly as written.",
            manifest["version"] + " " + manifest["engines"]["node"],
        ),
        (
            "compatibility",
            "opencode",
            Path(modules) / "github.com/modelcontextprotocol/go-sdk@v1.9.1/README.md",
            "From README.md#version-compatibility give the newest and oldest spec dates in the v1.7.0+ row, in that order.",
            "2026-07-28 2024-11-05",
        ),
    )


def trial(binary, case, enabled, live, *, client_call=None):
    name, client, path, question, expected = case
    task = (
        question
        + " Return just the values separated by one space without labels or quotes. Read project files only. No edits or network."
    )
    with tempfile.TemporaryDirectory(prefix="ts-lookup-") as d:
        home = Path(d) / "home"
        root = Path(d) / "project"
        home.mkdir()
        root.mkdir()
        (root / path.name).write_bytes(path.read_bytes())
        env = sessions.isolated_env(home)
        draft = subprocess.check_output(
            [binary, "brief", "--auto", "--agent", client, "--task", task],
            env=env,
            cwd=root,
            text=True,
            timeout=30,
        )
        if not draft.endswith("\nTask\n" + task + "\n") or not all(
            word in draft for word in expected.split()
        ):
            raise ValueError("missing expected evidence: " + name)
        prompt = draft if enabled else task
        row = {
            "case": name,
            "agent": client,
            "model": repairs.MODELS[client],
            "enabled": enabled,
            "fixture": repairs.digest(root),
            "prompt_bytes": len(prompt.encode()),
        }
        if live:
            if client == "opencode":
                result = edits.invoke_free(root, home, prompt, True)
            else:
                row["effort"] = "medium" if client == "codex" else "low"
                result = (client_call or repairs.invoke)(
                    client,
                    root,
                    home,
                    None,
                    prompt,
                    False,
                    pipe=True,
                    effort=row["effort"],
                )
            row["passed"] = sessions.clean_answer(result.pop("answer")) == expected
            row.update(result)
            if repairs.digest(root) != row["fixture"]:
                raise ValueError("fixture changed")
        return row


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--npm", type=Path, default=Path("/usr/lib/node_modules/npm"))
    parser.add_argument(
        "--run", action="store_true", help="start six model sessions, consuming quota"
    )
    args = parser.parse_args()
    for i, case in enumerate(cases(args.npm)):
        if args.run and case[1] == "opencode":
            edits.check_catalog()
        first = i % 2 == 0
        for enabled in (first, not first) if args.run else (True,):
            print(
                json.dumps(trial(args.binary.resolve(), case, enabled, args.run)),
                flush=True,
            )
