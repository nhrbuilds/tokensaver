"""Single-question CLI control on local Go standard library sources. Only --run contacts models."""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import repairs
import sessions

CASES = (
    (
        "codex",
        "strings/strings.go",
        "In strings.go which two functions does `Fields` pass control to for non-ASCII input (callee and predicate, with package qualifier where used)?",
        "FieldsFunc unicode.IsSpace",
    ),
    (
        "claude",
        "encoding/csv/reader.go",
        "In reader.go what units does FieldPos use for columns and what happens for a negative field index? Use the plural unit and the Go keyword.",
        "bytes panic",
    ),
    (
        "codex",
        "path/filepath/path.go",
        "In path.go which two sentinel errors does WalkDir convert to nil on exit? Give the identifiers in the order the final check tests them.",
        "SkipDir SkipAll",
    ),
    (
        "claude",
        "unicode/utf8/utf8.go",
        "In utf8.go what size does DecodeRune return for empty input and for a single ASCII byte, respectively? Check decodeRuneSlow too.",
        "0 1",
    ),
)


def trial(src, binary, index, enabled, live, *, client_call=None):
    agent, rel, query, expected = CASES[index]
    effort = "medium" if agent == "codex" else "low"
    task = (
        query
        + " Reply only with the two values separated by a single space. Read only project files. No network or edits."
    )
    with tempfile.TemporaryDirectory(prefix="ts-stdlib-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        path = root / Path(rel).name
        path.write_bytes((src / rel).read_bytes())
        prompt = task
        prepared = False
        if enabled:
            draft = subprocess.run(
                [str(binary), "brief", "--auto", "--agent", agent, "--task", task],
                env=sessions.isolated_env(home),
                cwd=root,
                capture_output=True,
                text=True,
                timeout=20,
                check=False,
            )
            if draft.returncode == 0 and draft.stdout.endswith(
                "\nTask\n" + task + "\n"
            ):
                prepared = True
                prompt = draft.stdout
        row = {
            "case": index,
            "agent": agent,
            "model": repairs.MODELS[agent],
            "effort": effort,
            "enabled": enabled,
            "prepared": prepared,
            "fixture": repairs.digest(root),
            "prompt_bytes": len(prompt.encode()),
        }
        if live:
            result = (client_call or repairs.invoke)(
                agent, root, home, None, prompt, False, pipe=True, effort=effort
            )
            row["passed"] = sessions.clean_answer(result.pop("answer")) == expected
            row.update(result)
        return row


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument(
        "--run",
        action="store_true",
        help="use eight CLI sessions on local standard library files",
    )
    args = parser.parse_args()
    src = (
        Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
        / "src"
    )
    for index in range(len(CASES)):
        first = index in (0, 3)
        for enabled in (first, not first) if args.run else (True,):
            print(
                json.dumps(trial(src, args.binary.resolve(), index, enabled, args.run)),
                flush=True,
            )


if __name__ == "__main__":
    main()
