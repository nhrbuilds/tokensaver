"""Verify complete file discovery via the CLI and a default-budget stdio shell."""

import argparse
import hashlib
import json
import os
import re
import shlex
import subprocess
import sysconfig
import tempfile
from contextlib import closing
from pathlib import Path

import check_replay
import pack_replay
import tiktoken
import view_replay

HEADER = "[paths grouped by directory]\n"
FOOTER = re.compile(r"\n… (?:(\d+) paths: )?tokensaver recall ([0-9a-f]{12})\n?\Z")


def expand(body):
    if not body.startswith(HEADER):
        return body
    paths = []
    for row in body.removeprefix(HEADER).removesuffix("\n").split("\n"):
        directory, *files = row.split(" ")
        if not files and directory:
            paths.append(directory)
        elif (
            len(files) >= 2
            and directory.endswith("/")
            and all(name and "/" not in name for name in files)
        ):
            paths.extend(directory + name for name in files)
        else:
            raise ValueError("invalid path group")
    return "".join(path + "\n" for path in paths)


def verify(raw, reply, recall):
    """Check the preview before allowing any retrieval from local storage."""
    if raw == reply:
        return None
    footer = FOOTER.search(reply)
    if not footer:
        raise ValueError("missing recall hint")
    count, key = footer.groups()
    body = reply[: footer.start()]
    total = raw.count("\n")
    extra = None
    if count:
        if int(count) != total or expand(body) != raw:
            raise ValueError("incorrect full result")
    else:
        status, _, body = body.partition("\n")
        m = re.fullmatch(
            r"exit 0; showing (\d+) of (\d+) paths, append --paths-after (\d+) for the rest",
            status,
        )
        if not m:
            raise ValueError("invalid preview")
        shown, expected, offset = map(int, m.groups())
        prefix = expand(body)
        if (
            shown != offset
            or expected != total
            or shown >= total
            or prefix.count("\n") != shown
            or not raw.startswith(prefix)
        ):
            raise ValueError("incorrect preview")
        args = ["recall", key, "--paths-after", str(shown)]
        tail = recall(args)
        if prefix + expand(tail) != raw:
            raise ValueError("incorrect continuation")
        extra = (f"tokensaver recall 012345abcdef --paths-after {shown}", tail)
    # Independent audit only. The client does not need this full copy.
    if recall(["recall", key]) != raw:
        raise ValueError("recall changed bytes")
    return extra


def replay(binary, npm, repo):
    go = (
        Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
        / "src"
    )
    python = Path(sysconfig.get_path("stdlib"))
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(s):
        return len(enc.encode_ordinary(s))

    with tempfile.TemporaryDirectory(prefix="ts-paths-") as tmp:
        home = Path(tmp)
        root = home / "project"
        root.mkdir()
        env = {
            "HOME": tmp,
            "PATH": os.environ["PATH"],
            "TOKENSAVER_ANALYTICS": "off",
            "TOKENSAVER_RUN": "paths",
            "TMPDIR": tmp,
        }

        def run(directory, args):
            result = subprocess.run(
                args,
                check=True,
                capture_output=True,
                cwd=directory,
                env=env,
                timeout=30,
            )
            if result.stderr:
                raise ValueError("unexpected command diagnostics")
            return result.stdout.decode()

        run(root, ["git", "init", "--quiet"])
        check_replay.snapshot(repo, root, check_replay.END)
        run(root, ["git", "add", "--", "internal"])
        schedule = [("internal", root, ["git", "ls-files"])]
        for directory, extension, subdirs in (
            (go, "go", ["net", "cmd/go"]),
            (python, "py", ["asyncio", "unittest"]),
            (npm, "js", ["lib", "node_modules"]),
        ):
            for sub in subdirs:
                schedule.append(
                    (
                        sub,
                        directory,
                        [
                            "rg",
                            "--no-config",
                            "--files",
                            "--sort",
                            "path",
                            "--glob",
                            "*." + extension,
                            "--",
                            sub,
                        ],
                    )
                )
        rows = []
        for name, directory, cmd in schedule:
            raw = run(directory, cmd)
            if not raw or not raw.endswith("\n"):
                raise ValueError("empty or incomplete fixture")

            def recall(args, directory=directory):
                return run(directory, [binary, *args])

            cli = run(directory, [binary, "run", *cmd])
            if verify(raw, cli, recall) is not None:
                raise ValueError("unexpected CLI preview")
            args = {"op": "shell", "command": cmd[0], "args": cmd[1:], "name": "paths"}
            with closing(
                view_replay.MCPServer(binary, directory, home, shell=True)
            ) as server:
                reply = view_replay.response_text(
                    server.request(
                        "tools/call", {"name": "condense", "arguments": args}
                    )
                )
            extra = verify(raw, reply, recall)
            first = sum(
                view_replay.token_counts(
                    args, check_replay.normalize_id(reply), enc
                ).values()
            )
            followup = 0 if extra is None else tokens(extra[0]) + tokens(extra[1])
            rows.append(
                {
                    "scope": name,
                    "paths": raw.count("\n"),
                    "sha256": hashlib.sha256(raw.encode()).hexdigest(),
                    "native": tokens(shlex.join(cmd)) + tokens(raw),
                    "cli": tokens(
                        "TOKENSAVER_RUN=paths "
                        + shlex.join(["tokensaver", "run", *cmd])
                    )
                    + tokens(check_replay.normalize_id(cli)),
                    "first": first,
                    "continuation": followup,
                    "mcp": first + followup,
                }
            )
    return report(rows)


def report(rows):
    if [r["scope"] for r in rows] != [
        "internal",
        "net",
        "cmd/go",
        "asyncio",
        "unittest",
        "lib",
        "node_modules",
    ]:
        raise ValueError("incomplete schedule")
    if any(r["first"] + r["continuation"] != r["mcp"] or r["paths"] <= 0 for r in rows):
        raise ValueError("inconsistent record")
    native = [r["native"] for r in rows]
    return {
        "encoding": "o200k_base",
        "revision": check_replay.END,
        "paths": sum(r["paths"] for r in rows),
        "cli": pack_replay.score(native, [r["cli"] for r in rows]),
        "mcp": pack_replay.score(native, [r["mcp"] for r in rows]),
        "rows": rows,
    }


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", required=True, type=Path)
    p.add_argument("--npm", type=Path, default=Path("/usr/lib/node_modules/npm"))
    p.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[1])
    options = p.parse_args()
    print(
        json.dumps(
            replay(
                options.binary.resolve(strict=True),
                options.npm.resolve(strict=True),
                options.repo.resolve(strict=True),
            ),
            indent=2,
        )
    )
