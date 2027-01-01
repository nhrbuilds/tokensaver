"""Check that readers correctly associate basenames with directories.

The default is local. --run sends two synthetic questions to the selected CLI.
"""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

import check_replay
import diff_sessions
import path_replay
import repairs
import sessions

TASK = (
    "Return every full relative path ending in /refund.ts or /refund.test.ts "
    "in listing order, separated by | with no spaces. Exclude other suffixes. "
    "On grouped rows prepend the directory to each filename."
)


def fixture(root):
    expected = []
    for region in ("east", "north", "south", "west"):
        for service in ("cart", "orders", "payments", "stock"):
            folder = root / "services" / region / service / "src" / "handlers"
            folder.mkdir(parents=True)
            names = [
                "add",
                "balance",
                "charge",
                "create",
                "delete",
                "get",
                "mark",
                "query",
                "refund.preview",
                "remove",
                "update",
            ]
            if (region, service) in {
                ("east", "cart"),
                ("south", "orders"),
                ("west", "payments"),
            }:
                names.append("refund")
            if (region, service) in {("north", "stock"), ("west", "payments")}:
                names.append("refund.test")
            for name in names:
                path = folder / (name + ".ts")
                path.touch()
                if name in ("refund", "refund.test"):
                    expected.append(path.relative_to(root).as_posix())
    return "|".join(sorted(expected))


def trial(binary, agent, grouped, live, exact=False):
    with tempfile.TemporaryDirectory(prefix="ts-listing-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        home.mkdir()
        answer = fixture(root)

        def run(*args):
            return subprocess.check_output(
                args,
                cwd=root,
                text=True,
                env={**sessions.isolated_env(home), "TOKENSAVER_RUN": "paths"},
                timeout=25,
            )

        args = ["rg", "--no-config", "--sort", "path", "--files", "services"]
        raw = run(*args)
        data = raw
        if grouped or exact:
            data = run(binary, "run", *args)
            if not data.startswith(path_replay.HEADER):
                raise ValueError("expected grouped listing")
            path_replay.verify(raw, data, lambda argv: run(binary, *argv))
            if exact:
                key = path_replay.FOOTER.search(data).group(2)
                data = run(binary, "recall", key, "--grep", r"/refund(\.test)?\.ts$")
                if data.splitlines() != answer.split("|"):
                    raise ValueError("incorrect filtered listing")
            else:
                data = check_replay.normalize_id(data)
        quoted = "".join("> " + line + "\n" for line in data.splitlines())
        row = diff_sessions.measure(
            binary,
            agent,
            True,
            live,
            root,
            home,
            repairs.digest(root),
            TASK,
            lambda prompt: (
                quoted in prompt and prompt.endswith("\nQuestion\n" + TASK + "\n")
            ),
            answer,
            evidence=data,
        )
        row["grouped"] = grouped
        if exact:
            row["selected"] = True
        return row


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--run", choices=["codex", "claude"])
    parser.add_argument("--selected", action="store_true")
    options = parser.parse_args()
    for agent in ("codex", "claude"):
        if options.run and options.run != agent:
            continue
        if options.selected:
            print(
                json.dumps(
                    trial(
                        options.binary.resolve(strict=True),
                        agent,
                        False,
                        bool(options.run),
                        True,
                    )
                ),
                flush=True,
            )
            continue
        for grouped in (agent == "codex", agent != "codex"):
            print(
                json.dumps(
                    trial(
                        options.binary.resolve(strict=True),
                        agent,
                        grouped,
                        bool(options.run),
                    )
                ),
                flush=True,
            )
