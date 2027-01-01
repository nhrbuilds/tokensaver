"""Compare explicit whole-line exclusions with cat and rg -nv on frozen reports."""

import argparse
import gzip
import hashlib
import json
import re
import shlex
import subprocess
import tempfile
from contextlib import closing
from pathlib import Path

import measure
import pack_replay
import sessions
import tiktoken
import view_replay

# These queries require knowledge of the format. Apply the same pattern
# to every capture in each family and compare with the same inverted search.
LOG = r"INFO .* status=(200|accepted)( worker=[0-9]+)?"
TEST = r"(=== RUN +[^ ]+| *--- PASS: .*|.* PASSED +\[ *[0-9]+%\]|.* \.\.\. ok)"


def cases():
    for entry in json.loads((measure.CORPUS / "manifest.json").read_text()):
        name = entry["name"]
        if not name.startswith(("logs-", "tests-")):
            continue
        data = gzip.decompress((measure.CORPUS / (name + ".gz")).read_bytes())
        if hashlib.sha256(data).hexdigest() != entry["sha256"]:
            raise ValueError("capture changed")
        body = data.decode()
        if body.startswith('{"Time":'):
            body = "".join(
                json.loads(line).get("Output", "") for line in body.splitlines()
            )
        yield name + ".log", body, LOG if name.startswith("logs-") else TEST


def verify(name, text, pattern, output, *, concise=False):
    """Derive line numbers and source text without reading the Go result."""
    original = text.splitlines(keepends=True)
    selected = [
        (i, s)
        for i, s in enumerate(original, 1)
        if not re.fullmatch(pattern, s.removesuffix("\n"))
    ]
    spans = []
    for i, line in selected:
        if not spans or spans[-1][-1][0] != i - 1:
            spans.append([])
        spans[-1].append((i, line))
    want = (
        json.dumps(name)
        + "\n"
        + f"{len(original) - len(selected)} of {len(original)} lines excluded by {json.dumps(pattern)}\n"
    )
    if concise:
        want = (
            json.dumps(name)
            + f" excluded {len(original) - len(selected)}/{len(original)} lines\n"
        )
    for span in spans:
        if not span[-1][1].endswith("\n"):
            raise ValueError("unexpected incomplete capture")
        label = (
            f"L{span[0][0]}"
            if concise and len(span) == 1
            else f"L{span[0][0]}-{span[-1][0]}"
        )
        want += label + "\n" + "".join(line for _, line in span)
    if want != output or not selected:
        raise ValueError("lost lines or unexpected filter result in " + name)
    if name.startswith("logs-"):
        if not all(marker in output for marker in ("ERROR", "WARNING")):
            raise ValueError("lost payment failure")
    elif "FAIL" not in output:
        raise ValueError("lost test failure")
    return "".join(f"{i}:{line}" for i, line in selected)


def replay(binary):
    enc = tiktoken.get_encoding("o200k_base")

    def tokens(text):
        return len(enc.encode_ordinary(text))

    rows = []
    with tempfile.TemporaryDirectory(prefix="ts-except-") as folder:
        root, home = Path(folder) / "project", Path(folder) / "home"
        root.mkdir()
        home.mkdir()
        env = {**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"}
        with closing(view_replay.MCPServer(binary, root, home)) as server:
            for name, text, pattern in cases():
                (root / name).write_text(text)
                args = {"op": "except", "path": name, "match": pattern}
                response = view_replay.response_text(
                    server.request(
                        "tools/call", {"name": "condense", "arguments": args}
                    )
                )
                expected = verify(name, text, pattern, response, concise=True)

                def run(cmd):
                    return subprocess.check_output(
                        cmd, env=env, cwd=root, text=True, timeout=10
                    )

                cli = run([binary, "select", "--exclude", pattern, name])
                rg = ["rg", "--no-config", "-nvx", pattern, name]
                if verify(name, text, pattern, cli) != expected or run(rg) != expected:
                    raise ValueError("different records for " + name)
                rows.append(
                    {
                        "file": name,
                        "raw": tokens(text),
                        "view": tokens(response),
                        "cli": tokens(cli),
                        "cat": tokens("cat " + name) + tokens(text),
                        "mcp": sum(
                            view_replay.token_counts(args, response, enc).values()
                        ),
                        "rg": tokens(shlex.join(rg)) + tokens(expected),
                    }
                )
    return report(rows)


def report(rows):
    if [r["file"] for r in rows] != [name for name, _, _ in cases()] or len(rows) != 24:
        raise ValueError("missing report")

    def score(source, target):
        return pack_replay.score([r[source] for r in rows], [r[target] for r in rows])

    return {
        "encoding": "o200k_base",
        "output": score("raw", "view"),
        "cli_output": score("raw", "cli"),
        "mcp_vs_cat": score("cat", "mcp"),
        "mcp_vs_rg": score("rg", "mcp"),
        "cases": rows,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    print(json.dumps(replay(parser.parse_args().binary.resolve(strict=True)), indent=2))
