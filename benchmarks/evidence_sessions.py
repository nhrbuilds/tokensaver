"""Recheck the four reader regression tasks. Only --run spends client quota."""

import argparse
import ast
import hashlib
import json
import os
import subprocess
import sys
import tempfile
from contextlib import closing
from pathlib import Path

import diff_sessions
import kiro_sessions
import locate_sessions as inventory
import reader_audit
import record_sessions as logs
import repairs
import selection_sessions as sequences
import sessions
import view_replay

CASES = (*sequences.CASES, "inventory", "records")

# Exercise the installed standard libraries, never code from the project.
# Keep observations as emitted by the runtime, separate from grading.
GO_PROBE = r"""
package main

import (
    "fmt"
    "io"
    "strings"
)

func main() {
    r := strings.NewReader("abcde")
    r.ReadByte()
    r.ReadRune()
    fmt.Printf("strings/reader.go initial %+v\n", r)
    offset, err := r.Seek(-3, io.SeekCurrent)
    fmt.Printf("Seek(-3, io.SeekCurrent) offset=%d err=%v state=%+v\n", offset, err, r)
    buf := make([]byte, 3)
    n, err := r.ReadAt(buf, 4)
    fmt.Printf("ReadAt(buf,4) data=%q n=%d err=%v err==io.EOF:%t state=%+v\n", buf, n, err, err == io.EOF, r)
}
"""
PY_PROBE = """
import sys
sys.modules['_bisect'] = None
import bisect
assert hasattr(bisect.bisect_left, '__code__')
assert hasattr(bisect.insort_left, '__code__')
a = ['a', 'bb', 'cc', 'ddd']
print('bisect.py Python functions, initial', a)
bisect.insort_left(a, 'xy', lo=2, key=len)
print("insort_left(a,'xy',lo=2,key=len) state", a)
print('bisect_left(a,2,key=len) returned', bisect.bisect_left(a, 2, key=len))
try:
    bisect.bisect_left(a, 2, lo=-1)
except ValueError as exc:
    print('bisect_left(a,2,lo=-1) raised', repr(exc))
"""


def observe(name, home):
    env = sessions.isolated_env(home)
    if name == "reader.go":
        (home / "probe.go").write_text(GO_PROBE)
        cmd = ["go", "run", "probe.go"]
        env.update(GOPROXY="off", CGO_ENABLED="0")
        if "GOCACHE" in os.environ:
            env["GOCACHE"] = os.environ["GOCACHE"]
    elif name == "bisect.py":
        cmd = [sys.executable, "-IB", "-c", PY_PROBE]
    else:
        raise ValueError("unknown library")
    return subprocess.check_output(cmd, cwd=home, env=env, text=True, timeout=120)


def evidence(binary, name, root, home):
    def local(*args):
        return subprocess.check_output(
            [binary, *args],
            cwd=root,
            env=sessions.isolated_env(home),
            text=True,
            timeout=20,
        )

    if name in sequences.CASES:
        digest, _, task, want = sequences.CASES[name]
        (root / name).write_bytes(sequences.fixture(name))
        trace = observe(name, home)
        return digest, task + kiro_sessions.READ_ONLY, want, trace
    if name == "inventory":
        want = inventory.fixture(root)
        data = local("locate", "--summary", "--path", "src", *inventory.TERMS)
        a, b, c, d, paths = want.split("|")
        rows = data.splitlines()
        if not (
            rows[1].endswith(f"files={a} lines={b}")
            and rows[2].endswith(f"files={c} lines={d}")
            and [json.loads(p) for p in rows[4:]] == paths.split(",")
        ):
            raise ValueError("wrong totals or intersection")
        return repairs.digest(root), inventory.TASK, want, data
    if name != "records":
        raise ValueError("unknown case")
    raw, want = logs.fixture()
    (root / "deploy.log").write_text(raw)
    data = local(
        "select",
        "--exclude",
        logs.EXCLUDE,
        "-m",
        logs.KEYS[0],
        "-m",
        logs.KEYS[1],
        "deploy.log",
    )
    keep = [
        line
        for line in raw.splitlines()
        if any(key in line for key in logs.KEYS) or "reason=" in line
    ]
    if [line for line in data.splitlines() if line.startswith("INFO ")] != keep:
        raise ValueError("missing or altered exception")
    return hashlib.sha256(raw.encode()).hexdigest(), logs.TASK, want, data


def controls():
    for label, pairs in reader_audit.samples().items():
        if label in ("selection", "inventory", "records"):
            for a, b in pairs:
                yield (a["case"] or label, a["agent"]), (a, b)


def check_capture(binary, name, data, want, home):
    """Independently compare CLI, MCP and the existing exact graders."""
    if name == "reader.go":
        patterns = [
            r"Seek.* err=(.+) state=.*",
            r"ReadAt.* n=(\d+) err=\w+ err==([^: ]+):true state=.* i:(-?\d+) prevRune:(-?\d+)\}",
        ]
    else:
        patterns = [
            r"insort_left.* state (.+)",
            r"bisect_left.* returned (\d+)",
            r"bisect_left.* raised ValueError\('([^']+)'\)",
        ]
    cli = [binary, "select"]
    for pattern in patterns:
        cli.extend(["--capture", pattern])
    raw = subprocess.check_output(
        [*cli, "-"],
        input=data,
        text=True,
        cwd=home,
        env=sessions.isolated_env(home),
        timeout=10,
    )
    with tempfile.TemporaryDirectory(prefix="trace-", dir=home) as tmp:
        root = Path(tmp)
        (root / "trace.log").write_text(data)
        with closing(view_replay.MCPServer(binary, root, home)) as server:
            args = {
                "op": "select",
                "name": "capture",
                "path": "trace.log",
                "args": patterns,
            }
            result = server.request(
                "tools/call", {"name": "condense", "arguments": args}
            )["result"]
            if result.get("isError") or result["content"][0]["text"] != raw:
                raise ValueError("MCP and CLI captures differ")
    rows = json.loads(raw)
    if [row["line"] for row in rows] != list(range(2, len(patterns) + 2)):
        raise ValueError("wrong trace lines")
    fields = [v for row in rows for v in row["values"]]
    if name == "bisect.py":
        fields[0] = ",".join(ast.literal_eval(fields[0]))
    if "|".join(fields) != want:
        raise ValueError("trace fields differ from the original expected answer")


def trial(binary, name, agent, live):
    with tempfile.TemporaryDirectory(prefix="ts-evidence-test-") as d:
        root, home = Path(d) / "project", Path(d) / "home"
        root.mkdir()
        home.mkdir()
        digest, task, want, data = evidence(binary, name, root, home)
        if name in sequences.CASES:
            check_capture(binary, name, data, want, home)
        control, _ = dict(controls())[name, agent]
        if (
            digest != control["fixture"]
            or len(task.encode()) != control["prompt_bytes"]
        ):
            raise ValueError("fixture or question changed")
        quoted = "".join("> " + line + "\n" for line in data.splitlines())
        row = diff_sessions.measure(
            binary,
            agent,
            True,
            live,
            root,
            home,
            repairs.digest(root),
            task,
            lambda prompt: (
                quoted in prompt and prompt.endswith("\nQuestion\n" + task + "\n")
            ),
            want,
            evidence=data,
        )
        return dict(
            row,
            case=name,
            fixture=digest,
            evidence_sha256=hashlib.sha256(data.encode()).hexdigest(),
        )


def report(rows):
    old = dict(controls())
    new = {}
    hashes = {}
    for row in rows:
        key = row["case"], row["agent"]
        if key in new or key not in old:
            raise ValueError("unexpected repeat or case")
        control, _ = old[key]
        if (
            row["fixture"] != control["fixture"]
            or row["model"] != repairs.MODELS[row["agent"]]
            or row["effort"] != "low"
            or not row["prepared"]
            or row["total"] != row["input"] + row["output"]
            or not 0 <= row["cache_read"] <= row["input"]
            or type(row["passed"]) is not bool
        ):
            raise ValueError("unmatched session")
        if (
            hashes.setdefault(row["case"], row["evidence_sha256"])
            != row["evidence_sha256"]
        ):
            raise ValueError("different evidence across clients")
        new[key] = (control, dict(row, tools=[]))
    if old.keys() != new.keys() or len(new) != 8:
        raise ValueError("incomplete comparison")
    return {
        "earlier": reader_audit.score(list(old.values())),
        "repeat": reader_audit.score(list(new.values())),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument(
        "--run", action="store_true", help="submit eight reviewed read-only requests"
    )
    opts = parser.parse_args()
    if opts.run and not opts.binary:
        parser.error("--run requires --binary")
    if opts.binary:
        for name in CASES:
            for agent in reader_audit.CLIENTS:
                print(
                    json.dumps(
                        trial(opts.binary.resolve(strict=True), name, agent, opts.run)
                    ),
                    flush=True,
                )
    else:
        print(json.dumps(report(reader_audit.read("evidence-sessions")), indent=2))
