"""Complete preservation checks: decode the agent's view back into records.

Each case builds its raw capture and the records that capture carries from the
same values. A decoder per format reads what TokenSaver returned and rebuilds
the records. A case passes only when the decoded list equals the expected list,
in order and with the same multiplicity, and every line of the view parses.

Records cover paths, line numbers, matches, diagnostics, affected files,
deletions, renames, changed values, exclusions (skips and ignores) and result
totals. Diagnostics include their source excerpts. Passing progress lines and
unchanged diff context are not records; the totals and the line positions they
imply are. A hunk whose body disagrees with its header does not parse, because
line numbers read from it would be wrong.

Run from the repository root with a freshly built replay binary:
    CGO_ENABLED=0 go build -buildvcs=false -o /tmp/replay ./benchmarks/replay
    python3 -B benchmarks/holdout_exhaustive.py --replay /tmp/replay \
        > benchmarks/holdout-exhaustive.json
"""

import argparse
import hashlib
import json
import os
import re
import subprocess
import tempfile
from collections import Counter
from pathlib import Path

import holdout
import measure
import replay_sources


def lines_of(items):
    return "".join(item + "\n" for item in items)


def case(name, fmt, argv, code, lines, expected):
    return {
        "name": name,
        "format": fmt,
        "argv": argv,
        "exit": code,
        "raw": lines_of(lines),
        "expected": expected,
    }


# Bug diagnosis


def pytest_case():
    lines = [f"tests/test_stock.py::test_bin_{i} PASSED" for i in range(70)]
    lines += [
        "tests/test_stock.py::test_reserve FAILED",
        "tests/test_stock.py::test_legacy SKIPPED (needs warehouse)",
        "tests/test_price.py::test_rounding FAILED",
        "=================================== FAILURES ===================================",
    ]
    expected = [("skip", "tests/test_stock.py::test_legacy", "needs warehouse")]
    failures = [
        ("test_reserve", "tests/test_stock.py", 57, "AssertionError", "assert 3 == 4"),
        (
            "test_rounding",
            "tests/test_price.py",
            112,
            "ValueError",
            "ValueError: bad cent",
        ),
    ]
    for name, path, row, kind, message in failures:
        lines += [
            f"________________________________ {name} ________________________________",
            "",
            f"    def {name}():",
            f">       check_{name}()",
            f"E       {message}",
            "",
            f"{path}:{row}: {kind}",
        ]
        expected += [
            ("statement", f"check_{name}()"),
            ("error", name, message),
            ("location", path, row, kind),
        ]
    lines += [
        "=========================== short test summary info ============================"
    ]
    for name, path, _, _, message in failures:
        lines.append(f"FAILED {path}::{name} - {message}")
        expected.append(("failed", f"{path}::{name}", message))
    lines.append(
        "=================== 2 failed, 70 passed, 1 skipped in 0.91s ===================="
    )
    expected.append(("total", "failed", 2))
    expected.append(("total", "passed", 70))
    expected.append(("total", "skipped", 1))
    return case("pytest-failures", "pytest", ["pytest", "-v"], 1, lines, expected)


def unittest_case():
    lines = [f"test_slot_{i} (tests.test_queue.Slots) ... ok" for i in range(45)]
    lines += [
        "test_drain (tests.test_queue.Drain) ... FAIL",
        "test_purge (tests.test_queue.Drain) ... skipped 'no broker'",
        "======================================================================",
        "FAIL: test_drain (tests.test_queue.Drain)",
        "----------------------------------------------------------------------",
        "Traceback (most recent call last):",
        '  File "tests/test_queue.py", line 64, in test_drain',
        "    drain(queue)",
        '  File "svc/queue.py", line 23, in drain',
        "    raise RuntimeError('queue stuck')",
        "RuntimeError: queue stuck",
        "----------------------------------------------------------------------",
        "Ran 47 tests in 0.11s",
        "FAILED (failures=1, skipped=1)",
    ]
    expected = [
        ("skip", "test_purge", "no broker"),
        ("failed", "test_drain", "tests.test_queue.Drain"),
        ("frame", "tests/test_queue.py", 64, "test_drain"),
        ("code", "drain(queue)"),
        ("frame", "svc/queue.py", 23, "drain"),
        ("code", "raise RuntimeError('queue stuck')"),
        ("error", "RuntimeError: queue stuck"),
        ("total", "ran", 47),
        ("total", "failures", 1),
        ("total", "skipped", 1),
    ]
    argv = ["python3", "-m", "unittest", "-v", "tests.test_queue"]
    return case("unittest-failure", "unittest", argv, 1, lines, expected)


def jest_case():
    lines = [f"PASS src/ledger/part{i}.test.js" for i in range(40)]
    lines += ["FAIL src/ledger/balance.test.js"]
    expected = [("suite", "src/ledger/balance.test.js")]
    for name, want, got, row in (
        ("carries the remainder", 250, 249, 31),
        ("rejects overdraft", 0, -5, 58),
    ):
        lines += [
            f"  ● balance › {name}",
            "    expect(received).toBe(expected)",
            f"    Expected: {want}",
            f"    Received: {got}",
            f"      at Object.toBe (src/ledger/balance.test.js:{row}:9)",
        ]
        expected += [
            ("failed", f"balance › {name}"),
            ("matcher", "expect(received).toBe(expected)"),
            ("value", "Expected", want),
            ("value", "Received", got),
            ("location", "src/ledger/balance.test.js", row, 9),
        ]
    lines += [
        "Test Suites: 1 failed, 40 passed, 41 total",
        "Tests:       2 failed, 160 passed, 162 total",
    ]
    expected += [("suites", 1, 40, 41), ("tests", 2, 160, 162)]
    return case("jest-failures", "jest", ["npm", "test"], 1, lines, expected)


def mypy_case():
    lines, expected = [], []

    def add(path, row, level, message, code=""):
        tail = f"  [{code}]" if code else ""
        lines.append(f"{path}:{row}: {level}: {message}{tail}")
        expected.append(("diagnostic", path, row, level, message, code))

    for i in range(70):
        add(f"pkg/probe{i}.py", 4 + i % 9, "note", f"Revealed type is 'Probe{i}'")
    add("pkg/load.py", 41, "error", "Name 'cfg' is not defined", "name-defined")
    add("pkg/load.py", 52, "error", "Missing return statement", "return")
    add("pkg/load.py", 52, "error", "Missing return statement", "return")
    lines.append("Found 3 errors in 1 file (checked 71 source files)")
    expected.append(("found", 3, 1, 71))
    return case("mypy-errors", "mypy", ["mypy", "pkg"], 1, lines, expected)


# Multi-file change


class Diff:
    """Build a unified diff and the records of its changed lines together."""

    def __init__(self):
        self.lines, self.expected = [], []

    def file(self, old, new, kind="modify", similarity=None):
        self.lines.append(f"diff --git a/{old} b/{new}")
        if kind == "delete":
            self.lines.append("deleted file mode 100644")
        elif kind == "add":
            self.lines.append("new file mode 100644")
        elif kind == "rename":
            self.lines += [
                f"similarity index {similarity}%",
                f"rename from {old}",
                f"rename to {new}",
            ]
        self.expected.append(("file", kind, old, new))
        if similarity != 100:
            self.lines += [
                "--- " + ("/dev/null" if kind == "add" else f"a/{old}"),
                "+++ " + ("/dev/null" if kind == "delete" else f"b/{new}"),
            ]
        self.path = (old, new)

    def hunk(self, old_at, new_at, body):
        """body holds (sign, text) pairs; sign is ' ', '-' or '+'."""
        before = sum(sign != "+" for sign, _ in body)
        after = sum(sign != "-" for sign, _ in body)
        self.lines.append(f"@@ -{old_at},{before} +{new_at},{after} @@")
        for sign, text in body:
            self.lines.append(sign + text)
            if sign == "-":
                self.expected.append(("removed", self.path[0], old_at, text))
            elif sign == "+":
                self.expected.append(("added", self.path[1], new_at, text))
            old_at += sign != "+"
            new_at += sign != "-"


def context(tag, n):
    return [(" ", f"    {tag}_{j} = {j}") for j in range(n)]


def edit_diff_case():
    diff = Diff()
    for i in range(7):
        path = f"app/invoice{i}.py"
        diff.file(path, path)
        diff.hunk(
            30 + 4 * i,
            30 + 4 * i,
            context(f"head{i}", 14)
            + [("-", f"    due_{i} = net"), ("+", f"    due_{i} = net + levy")]
            + context(f"tail{i}", 14),
        )
    return case("diff-edits", "diff", ["git", "diff"], 0, diff.lines, diff.expected)


def rename_delete_diff_case():
    diff = Diff()
    for i in range(12):
        diff.file(f"old/mod{i}.py", f"new/mod{i}.py", "rename", 100)
    diff.file("old/core.py", "new/core.py", "rename", 92)
    diff.hunk(
        8,
        8,
        context("pre", 8)
        + [("-", "LIMIT = 10"), ("+", "LIMIT = 25")]
        + context("post", 8),
    )
    for i in range(6):
        diff.file(f"legacy/shim{i}.py", f"legacy/shim{i}.py", "delete")
        diff.hunk(1, 0, [("-", f"def shim_{i}_{j}(): pass") for j in range(25)])
    diff.file("new/notes.md", "new/notes.md", "add")
    diff.hunk(0, 1, [("+", "# Moved modules"), ("+", "See new/.")])
    return case(
        "diff-renames-deletions", "diff", ["git", "diff"], 0, diff.lines, diff.expected
    )


def status_case():
    lines = ["On branch chore/reshape"]
    expected = [("branch", "chore/reshape")]
    lines.append("Changes not staged for commit:")
    changes = [("modified", f"lib/unit{i}.go") for i in range(30)]
    changes += [
        ("deleted", "lib/stale.go"),
        ("renamed", "lib/a.go -> lib/b.go"),
        ("new file", "lib/fresh.go"),
    ]
    for state, path in changes:
        lines.append(f"\t{state + ':':<12}{path}")
        expected.append(("change", state, path))
    lines += ["Untracked files:", "\tlib/scratch.txt"]
    expected.append(("untracked", "lib/scratch.txt"))
    return case("status-changes", "status", ["git", "status"], 0, lines, expected)


def grep_records(name, argv, matches):
    lines = [f"{p}:{n}:{text}" for p, n, text in matches]
    expected = [("match", p, n, text) for p, n, text in matches]
    return case(name, "grep", argv, 0, lines, expected)


def grep_change_case():
    matches = []
    for i in range(22):
        path = f"internal/mail/sender{i}.go"
        matches += [
            (path, 12 + i, f"func send{i}() {{ render(body) }}"),
            (path, 80 + i, f"func retry{i}() {{ render(header) }}"),
        ]
    return grep_records(
        "grep-call-sites", ["grep", "-rn", "render", "internal"], matches
    )


# Large reference listings


def large_grep_case():
    matches = []
    for i in range(90):
        path = f"web/views/{'admin' if i % 3 else 'shop'}/page{i}.tsx"
        for j in range(6):
            matches.append(
                (path, 5 + 17 * j + i % 5, f"  const row{j} = useAccount(id{i})")
            )
    return grep_records("grep-large", ["grep", "-rn", "useAccount", "web"], matches)


def repeated_grep_case():
    matches = [
        (f"jobs/task{i}.py", row, "    session.commit()")
        for i in range(120)
        for row in (14, 15, 40)
    ]
    return grep_records("rg-identical-lines", ["rg", "-n", "commit", "jobs"], matches)


def find_case():
    paths = [f"assets/pack{i // 40}/sprite_{i * 7 % 997:03d}.png" for i in range(480)]
    return case(
        "find-large",
        "paths",
        ["find", "assets", "-name", "*.png"],
        0,
        paths,
        [("path", p) for p in paths],
    )


# Compiler and test diagnostics


def tsc_case():
    lines, expected = [], []
    for i in range(130):
        path, row, col = f"ui/forms/field{i}.ts", 14 + 3 * i, 5 + i % 4
        message = f"Property 'label{i}' does not exist on type 'Field'."
        lines.append(f"{path}({row},{col}): error TS2339: {message}")
        expected.append(("diagnostic", path, row, col, "error", "TS2339", message))
    message = "Type 'null' is not assignable to type 'Date'."
    lines.append(f"ui/clock.ts(9,2): error TS2322: {message}")
    expected.append(("diagnostic", "ui/clock.ts", 9, 2, "error", "TS2322", message))
    argv = ["tsc", "--noEmit", "--pretty", "false"]
    return case("tsc-errors", "tsc", argv, 2, lines, expected)


def gcc_case():
    lines, expected = [], []
    for i in range(40):
        row = 120 + 6 * i
        message = f"unused variable 'tmp_{i}' [-Wunused-variable]"
        lines += [
            f"ring.c: In function 'spin_{i}':",
            f"ring.c:{row}:9: warning: {message}",
            f"{row:5d} |     int tmp_{i};",
            "      |         ^~~~~",
        ]
        expected.append(("diagnostic", "ring.c", row, 9, "warning", message))
        expected.append(("source", row, f"    int tmp_{i};"))
    message = "'ring' undeclared (first use in this function)"
    lines += [
        "ring.c: In function 'close_ring':",
        f"ring.c:902:5: error: {message}",
        "  902 |     ring->open = 0;",
        "      |     ^~~~",
    ]
    expected.append(("diagnostic", "ring.c", 902, 5, "error", message))
    expected.append(("source", 902, "    ring->open = 0;"))
    return case(
        "gcc-diagnostics", "gcc", ["gcc", "-c", "-Wall", "ring.c"], 1, lines, expected
    )


def gobuild_case():
    lines, expected = [], []
    for i in range(18):
        lines.append(f"# depot/internal/zone{i}")
        expected.append(("package", f"depot/internal/zone{i}"))
        for j in range(7):
            path, row = f"internal/zone{i}/bay.go", 20 + 11 * j + i
            message = f"undefined: crate{i}_{j}"
            lines.append(f"{path}:{row}:3: {message}")
            expected.append(("diagnostic", path, row, 3, message))
    return case(
        "go-build-errors", "gobuild", ["go", "build", "./..."], 1, lines, expected
    )


def cargo_case():
    lines = [f"   Compiling crate-{i} v1.{i}.0" for i in range(200)]
    expected = []
    for i in range(6):
        row = 40 + 13 * i
        message = f"cannot find value `rate_{i}` in this scope"
        lines += [
            f"error[E0425]: {message}",
            f"  --> src/fee{i}.rs:{row}:11",
            "   |",
            f"{row} |     apply(rate_{i});",
            "   |           ^^^^^^ not found in this scope",
            "",
        ]
        expected += [
            ("diagnostic", "E0425", message),
            ("location", f"src/fee{i}.rs", row, 11),
            ("source", row, f"    apply(rate_{i});"),
            ("label", "not found in this scope"),
        ]
    lines.append("error: could not compile `fees` (lib) due to 6 previous errors")
    expected.append(("summary", "fees", 6))
    return case("cargo-errors", "cargo", ["cargo", "build"], 101, lines, expected)


def gotest_case():
    """TokenSaver captures go test as test2json events."""
    events, expected = [], []

    def event(action, test=None, output=None):
        item = {"Action": action, "Package": "depot/merge"}
        if test:
            item["Test"] = test
        if output is not None:
            item["Output"] = output + "\n"
        events.append(json.dumps(item))

    def run(name, verdict, logs):
        event("run", name)
        for line in [f"=== RUN   {name}", *logs, f"--- {verdict}: {name} (0.00s)"]:
            event("output", name, line)
        event(verdict.lower(), name)

    for i in range(160):
        run(f"TestCell{i}", "PASS", [])
    for i, row in enumerate((33, 71, 104)):
        name, message = f"TestMerge{i}", f"merge {i} = {10 + i}, want {20 + i}"
        run(name, "FAIL", [f"    merge_test.go:{row}: {message}"])
        expected += [("location", "merge_test.go", row, message), ("failed", name)]
    run("TestRemote", "SKIP", ["    merge_test.go:140: no network"])
    for line in ("FAIL", "FAIL\tdepot/merge\t0.204s"):
        event("output", output=line)
    event("fail")
    expected += [
        ("location", "merge_test.go", 140, "no network"),
        ("skip", "TestRemote"),
        ("package", "depot/merge", "FAIL"),
        ("total", "passed", 160),
    ]
    argv = ["go", "test", "-v", "./..."]
    return case("go-test-failures", "gotest", argv, 1, events, expected)


# Infrastructure


def terraform_plan_case():
    lines, expected = [], []
    for i in range(1, 36):
        lines += [
            f"Refreshing state... [id=vol-{i:04d}]",
            "",
            f"  # aws_ebs_volume.data{i} is unchanged",
            "",
        ]
        expected += [
            ("refresh", f"vol-{i:04d}"),
            ("unchanged", f"aws_ebs_volume.data{i}"),
        ]
    for address, action, mark, attributes in (
        (
            "aws_instance.bastion",
            "will be created",
            "+",
            [("+", "instance_type", '"t3.nano"')],
        ),
        (
            "aws_db_instance.main",
            "will be updated in-place",
            "~",
            [("~", "storage", "20 -> 80")],
        ),
        (
            "aws_s3_bucket.tmp",
            "will be destroyed",
            "-",
            [("-", "bucket", '"tmp-dumps"')],
        ),
    ):
        kind, label = address.split(".")
        lines += [f"  # {address} {action}", f'  {mark} resource "{kind}" "{label}" {{']
        expected.append(("resource", address, action, mark))
        for sign, key, value in attributes:
            lines.append(f"      {sign} {key} = {value}")
            expected.append(("attribute", address, sign, key, value))
        lines.append("    }")
    lines.append("Plan: 1 to add, 1 to change, 1 to destroy.")
    expected.append(("plan", 1, 1, 1))
    return case(
        "terraform-plan", "terraform", ["terraform", "plan"], 0, lines, expected
    )


def terraform_replace_case():
    lines = [
        "Refreshing state... [id=lb-77aa]",
        "  # aws_lb.edge must be replaced",
        '-/+ resource "aws_lb" "edge" {}',
        "Plan: 1 to add, 0 to change, 1 to destroy.",
    ]
    expected = [
        ("refresh", "lb-77aa"),
        ("resource", "aws_lb.edge", "must be replaced", "-/+"),
        ("plan", 1, 0, 1),
    ]
    return case(
        "terraform-replace", "terraform", ["terraform", "plan"], 0, lines, expected
    )


def describe_case():
    rows = [
        ("Name", "api-6f7d-xk2"),
        ("Namespace", "edge"),
        ("Status", "Pending"),
    ]
    container = [
        ("Image", "registry.local/api:5.4.2"),
        ("Ready", "False"),
        ("Restart Count", "9"),
    ]
    events = [
        ("Warning", "BackOff", "3m", "kubelet", "Back-off restarting failed container"),
        ("Warning", "Unhealthy", "40s", "kubelet", "Liveness probe failed: timeout"),
        ("Normal", "Pulled", "15m", "kubelet", "Container image already present"),
    ]
    lines = [f"{k + ':':<18}{v}" for k, v in rows] + ["Containers:", "  api:"]
    lines += [f"    {k + ':':<16}{v}" for k, v in container]
    lines += ["Events:", "  Type     Reason     Age   From      Message"]
    lines += [f"  {t:<9}{r:<11}{a:<6}{f:<10}{m}" for t, r, a, f, m in events]
    expected = [("field", k, v) for k, v in rows]
    expected.append(("container", "api"))
    expected += [("field", k, v) for k, v in container]
    expected += [("event", *event) for event in events]
    argv = ["kubectl", "describe", "pod", "api-6f7d-xk2"]
    return case("kubectl-describe", "describe", argv, 0, lines, expected)


DOCKER_COLUMNS = (
    "CONTAINER ID",
    "IMAGE",
    "COMMAND",
    "CREATED",
    "STATUS",
    "PORTS",
    "NAMES",
)


def docker_case():
    widths = (15, 21, 16, 15, 24, 18, 0)
    rows = []
    for i in range(36):
        state = "Exited (137) 2 hours ago" if i == 17 else "Up 5 hours"
        rows.append(
            (
                f"{0xABC000000000 + i * 4099:012x}",
                f"depot/relay-{i:02d}",
                '"/bin/relay"',
                "6 hours ago",
                state,
                "" if i == 17 else f"{9000 + i}/tcp",
                f"relay-{i:02d}",
            )
        )
    table = [DOCKER_COLUMNS, *rows]
    lines = ["".join(v.ljust(w) for v, w in zip(row, widths)).rstrip() for row in table]
    expected = [("container", *row) for row in rows]
    return case("docker-ps", "docker", ["docker", "ps", "-a"], 0, lines, expected)


BUILDERS = (
    pytest_case,
    unittest_case,
    jest_case,
    mypy_case,
    edit_diff_case,
    rename_delete_diff_case,
    status_case,
    grep_change_case,
    large_grep_case,
    repeated_grep_case,
    find_case,
    tsc_case,
    gcc_case,
    gobuild_case,
    cargo_case,
    gotest_case,
    terraform_plan_case,
    terraform_replace_case,
    describe_case,
    docker_case,
)


def cases():
    return [build() for build in BUILDERS]


class Undecodable(ValueError):
    """A line of the view that the format's decoder cannot account for."""


def records(rules, lines):
    """Apply the first matching (pattern, handler) rule to every line."""
    out = []
    for line in lines:
        for pattern, handle in rules:
            match = re.fullmatch(pattern, line)
            if match:
                if handle:
                    out += handle(match)
                break
        else:
            raise Undecodable(f"unparsed line: {line!r}")
    return out


def counts(text):
    return [(kind, int(n)) for n, kind in re.findall(r"(\d+) (\w+)", text)]


def decode_pytest(lines):
    totals, claimed, name = [], [], [None]

    def test_name(m):
        name[0] = m[1]
        return []

    def total(m):
        totals.extend(counts(m[1]))
        return [("total", kind, n) for kind, n in counts(m[1])]

    out = records(
        [
            (r"pytest: (.+)", lambda m: claimed.append(m[1]) or []),
            (r"\S+::\S+ (?:PASSED|FAILED)", None),
            (r"(\S+::\S+) SKIPPED \((.+)\)", lambda m: [("skip", m[1], m[2])]),
            (r"=+ (?:FAILURES|short test summary info) =+", None),
            (r"_+ (\w+) _+", test_name),
            (r"    def \w+\(\):", None),
            (r">       (.+)", lambda m: [("statement", m[1])]),
            (r"E       (.+)", lambda m: [("error", name[0], m[1])]),
            (r"(\S+):(\d+): (\w+)", lambda m: [("location", m[1], int(m[2]), m[3])]),
            (r"FAILED (\S+) - (.+)", lambda m: [("failed", m[1], m[2])]),
            (r"=+ (.+) in [\d.]+s =+", total),
            (r"", None),
        ],
        lines,
    )
    for text in claimed:
        if sorted(counts(text)) != sorted(totals):
            raise Undecodable(f"summary header disagrees with totals: {text!r}")
    return out


def decode_unittest(lines):
    return records(
        [
            (r"\w+ \([\w.]+\) \.\.\. (?:ok|FAIL)", None),
            (
                r"(\w+) \([\w.]+\) \.\.\. skipped '(.*)'",
                lambda m: [("skip", m[1], m[2])],
            ),
            (r"FAIL: (\w+) \(([\w.]+)\)", lambda m: [("failed", m[1], m[2])]),
            (r"=+|-+|Traceback \(most recent call last\):", None),
            (
                r'  File "(.+)", line (\d+), in (\w+)',
                lambda m: [("frame", m[1], int(m[2]), m[3])],
            ),
            (r"    (.+)", lambda m: [("code", m[1])]),
            (r"(\w+(?:Error|Exception): .+)", lambda m: [("error", m[1])]),
            (r"Ran (\d+) tests in [\d.]+s", lambda m: [("total", "ran", int(m[1]))]),
            (
                r"FAILED \((.+)\)",
                lambda m: [
                    ("total", k, int(n)) for k, n in re.findall(r"(\w+)=(\d+)", m[1])
                ],
            ),
        ],
        lines,
    )


def decode_jest(lines):
    return records(
        [
            (r"PASS \S+", None),
            (r"FAIL (\S+)", lambda m: [("suite", m[1])]),
            (r"  ● (.+)", lambda m: [("failed", m[1])]),
            (r"    (expect\(.+)", lambda m: [("matcher", m[1])]),
            (
                r"    (Expected|Received): (-?\d+)",
                lambda m: [("value", m[1], int(m[2]))],
            ),
            (
                r"      at .+ \((.+):(\d+):(\d+)\)",
                lambda m: [("location", m[1], int(m[2]), int(m[3]))],
            ),
            (
                r"Test Suites: (\d+) failed, (\d+) passed, (\d+) total",
                lambda m: [("suites", int(m[1]), int(m[2]), int(m[3]))],
            ),
            (
                r"Tests:       (\d+) failed, (\d+) passed, (\d+) total",
                lambda m: [("tests", int(m[1]), int(m[2]), int(m[3]))],
            ),
        ],
        lines,
    )


def decode_mypy(lines):
    return records(
        [
            (
                r"(\S+):(\d+): (note|error): (.+?)(?:  \[([\w-]+)\])?",
                lambda m: [("diagnostic", m[1], int(m[2]), m[3], m[4], m[5] or "")],
            ),
            (
                r"Found (\d+) errors in (\d+) file \(checked (\d+) source files\)",
                lambda m: [("found", int(m[1]), int(m[2]), int(m[3]))],
            ),
        ],
        lines,
    )


def decode_diff(lines):
    out = []
    state = {"old": None, "new": None, "kind": None, "emitted": True}
    left, at = [0, 0], [0, 0]

    def emit():
        if not state["emitted"]:
            out.append(("file", state["kind"], state["old"], state["new"]))
            state["emitted"] = True

    def closed():
        if left != [0, 0]:
            raise Undecodable(
                f"hunk in {state['new']} is {left[0]} old and {left[1]} new lines "
                "short of its header"
            )

    for line in lines:
        if left != [0, 0] and line[:1] in (" ", "-", "+"):
            sign, text = line[0], line[1:]
            if sign == "-":
                out.append(("removed", state["old"], at[0], text))
            elif sign == "+":
                out.append(("added", state["new"], at[1], text))
            for side, other in ((0, "+"), (1, "-")):
                if sign != other:
                    at[side] += 1
                    left[side] -= 1
            if min(left) < 0:
                raise Undecodable(f"hunk in {state['new']} exceeds its header")
            continue
        skip = re.fullmatch(r"… (\d+) unchanged lines omitted", line)
        if skip and left != [0, 0]:
            for side in (0, 1):
                at[side] += int(skip[1])
                left[side] -= int(skip[1])
            if min(left) < 0:
                raise Undecodable(f"hunk in {state['new']} exceeds its header")
            continue
        closed()
        if m := re.fullmatch(r"diff --git a/(\S+) b/(\S+)", line):
            emit()
            state.update(old=m[1], new=m[2], kind="modify", emitted=False)
        elif line.startswith("deleted file mode "):
            state["kind"] = "delete"
        elif line.startswith("new file mode "):
            state["kind"] = "add"
        elif line in (f"rename from {state['old']}", f"rename to {state['new']}"):
            state["kind"] = "rename"
        elif re.fullmatch(r"similarity index \d+%|index \S+(?: \d+)?", line):
            pass
        elif line in (f"--- a/{state['old']}", "--- /dev/null"):
            emit()
        elif line in (f"+++ b/{state['new']}", "+++ /dev/null"):
            pass
        elif m := re.fullmatch(r"@@ -(\d+),(\d+) \+(\d+),(\d+) @@", line):
            emit()
            at[:] = int(m[1]), int(m[3])
            left[:] = int(m[2]), int(m[4])
        else:
            raise Undecodable(f"unparsed line: {line!r}")
    closed()
    emit()
    return out


def decode_status(lines):
    return records(
        [
            (r"On branch (\S+)", lambda m: [("branch", m[1])]),
            (r"Changes not staged for commit:|Untracked files:", None),
            (
                r"\t(modified|deleted|renamed|new file): +(.+)",
                lambda m: [("change", m[1], m[2])],
            ),
            (r"\t(\S+)", lambda m: [("untracked", m[1])]),
        ],
        lines,
    )


def decode_grep(lines):
    rule = (r"([^:\s]+):(\d+):(.*)", lambda m: [("match", m[1], int(m[2]), m[3])])
    return records([rule], lines)


def decode_paths(lines):
    if lines[:1] != ["[paths grouped by directory]"]:
        return records([(r"(\S+/\S+)", lambda m: [("path", m[1])])], lines)
    rule = (
        r"(\S+/)((?: [^\s/]+)+)",
        lambda m: [("path", m[1] + name) for name in m[2].split()],
    )
    return records([rule], lines[1:])


def decode_tsc(lines):
    rule = (
        r"(\S+)\((\d+),(\d+)\): (error) (TS\d+): (.+)",
        lambda m: [("diagnostic", m[1], int(m[2]), int(m[3]), m[4], m[5], m[6])],
    )
    return records([rule], lines)


def decode_gcc(lines):
    return records(
        [
            (r"\S+: In function '\w+':", None),
            (
                r"(\S+):(\d+):(\d+): (warning|error): (.+)",
                lambda m: [("diagnostic", m[1], int(m[2]), int(m[3]), m[4], m[5])],
            ),
            (r" *(\d+) \| (.*)", lambda m: [("source", int(m[1]), m[2])]),
            (r" +\| +\^~*", None),
        ],
        lines,
    )


def decode_gobuild(lines):
    return records(
        [
            (r"# (\S+)", lambda m: [("package", m[1])]),
            (
                r"(\S+):(\d+):(\d+): (.+)",
                lambda m: [("diagnostic", m[1], int(m[2]), int(m[3]), m[4])],
            ),
        ],
        lines,
    )


def decode_cargo(lines):
    located = []  # line numbers of the locations under the current diagnostic

    def diagnostic(m):
        located.clear()
        return [("diagnostic", m[1], m[2])]

    def location(m):
        located.append(int(m[2]))
        return [("location", m[1], int(m[2]), int(m[3]))]

    def shared(m):
        if not located:
            raise Undecodable(f"shared excerpt without a location: {m[0]!r}")
        return [("source", row, m[1]) for row in located]

    return records(
        [
            (r" *Compiling \S+ v\S+", None),
            (r" *error\[(E\d+)\]: (.+)", diagnostic),
            (r" *--> (\S+):(\d+):(\d+)", location),
            (r" *@ \| (.*)", shared),
            (r" *(\d+) \| (.*)", lambda m: [("source", int(m[1]), m[2])]),
            (r" *\| +\^+ (.+)", lambda m: [("label", m[1])]),
            (r" *\d+: (.+)", lambda m: [("label", m[1])]),
            (r" *\||", None),
            (
                r" *error: could not compile `(\w+)` \(lib\) due to (\d+) previous errors",
                lambda m: [("summary", m[1], int(m[2]))],
            ),
        ],
        lines,
    )


def decode_gotest(lines):
    """Read raw go test output or TokenSaver's grouped summary of it."""
    passes, claimed, failed = [], [], []

    def summary(m):
        claimed.append((int(m[1]), int(m[2])))
        return []

    def failure(m):
        failed.append(m[1])
        return [("failed", m[1])]

    out = records(
        [
            (r"Go test: (\d+) passed, (\d+) failed, .*", summary),
            (r"\S+ \[FAIL\]|\S+ \(\d+ passed, \d+ failed\)|  \[FAIL\] \S+", None),
            (r"=== RUN   \S+| *FAIL|", None),
            (r"--- PASS: (\S+) \([\d.]+s\)", lambda m: passes.append(m[1]) or []),
            (
                r" +(\S+_test\.go):(\d+): (.+)",
                lambda m: [("location", m[1], int(m[2]), m[3])],
            ),
            (r" *--- FAIL: (\S+) \([\d.]+s\)", failure),
            (r" *--- SKIP: (\S+) \([\d.]+s\)", lambda m: [("skip", m[1])]),
            (r" *(FAIL)\t(\S+)\t[\d.]+s", lambda m: [("package", m[2], m[1])]),
        ],
        lines,
    )
    for _, count in claimed:
        if count != len(failed):
            raise Undecodable("failure count disagrees with the failures shown")
    passed = claimed[0][0] if claimed else len(passes)
    return [*out, ("total", "passed", passed)]


def decode_terraform(lines):
    pending, current = [], [None]

    def heading(m):
        pending[:] = [m[1], m[2]]
        return []

    def block(m):
        if not pending or pending[0] != f"{m[2]}.{m[3]}":
            raise Undecodable(f"resource block without its heading: {m[0]!r}")
        current[0] = pending[0]
        out = [("resource", pending[0], pending[1], m[1])]
        pending.clear()
        return out

    out = records(
        [
            (
                r"(?:Refreshing state\.\.\. \[id=|refresh id=)([\w-]+)\]?",
                lambda m: [("refresh", m[1])],
            ),
            (
                r"  # (\S+) is unchanged|unchanged (\S+)",
                lambda m: [("unchanged", m[1] or m[2])],
            ),
            (r"  # (\S+) ((?:will|must) .+)", heading),
            (r' *(\S+) resource "(\w+)" "(\w+)" \{\}?', block),
            (
                r"      ([+~-]) (\w+) += (.+)",
                lambda m: [("attribute", current[0], m[1], m[2], m[3])],
            ),
            (r"    \}|", None),
            (
                r"Plan: (\d+) to add, (\d+) to change, (\d+) to destroy\.",
                lambda m: [("plan", int(m[1]), int(m[2]), int(m[3]))],
            ),
        ],
        lines,
    )
    if pending:
        raise Undecodable(f"resource heading without its block: {pending[0]}")
    return out


def decode_describe(lines):
    return records(
        [
            (r"Containers:|Events:|  Type +Reason +Age +From +Message", None),
            (r"  (\S+):", lambda m: [("container", m[1])]),
            (
                r"  (Normal|Warning) +(\S+) +(\S+) +(\S+) +(.+)",
                lambda m: [("event", *m.groups())],
            ),
            (r" *([A-Z][\w ]*): +(\S.*)", lambda m: [("field", m[1], m[2])]),
        ],
        lines,
    )


def decode_docker(lines):
    """Read a fixed-width or a space-separated table by its own header.

    A column the header does not name is None in the rebuilt record.
    """
    shared = {}
    while lines and lines[0].startswith("[every row] "):
        match = re.fullmatch(r"\[every row\] ([^:]+): (.+)", lines[0])
        if not match or match[1] in shared or match[1] not in DOCKER_COLUMNS:
            raise Undecodable(f"unparsed line: {lines[0]!r}")
        shared[match[1]] = "" if match[2] == "-" else match[2]
        lines = lines[1:]
    if not lines:
        raise Undecodable("empty table")
    header = lines[0]
    names = re.split(r" {2,}", header.strip())
    known = {*DOCKER_COLUMNS, "NAME"} - set(shared)
    if len(set(names)) != len(names) or not set(names) <= known:
        raise Undecodable(f"unknown table header: {header!r}")
    starts = [header.index(n) for n in names]
    aligned = names == list(DOCKER_COLUMNS)
    out = []
    for line in lines[1:]:
        if aligned:
            ends = [*starts[1:], len(line)]
            cells = [line[a:b].strip() for a, b in zip(starts, ends)]
        else:
            cells = re.split(r" {2,}", line)
            # Only the ports cell can be empty, and it is the last one.
            if names[-1] == "PORTS" and len(cells) == len(names) - 1:
                cells.append("")
            cells = ["" if cell == "-" else cell for cell in cells]
        bad_id = aligned and not re.fullmatch(r"[0-9a-f]{12}", cells[0])
        if len(cells) != len(names) or bad_id:
            raise Undecodable(f"unparsed row: {line!r}")
        row = dict(zip(names, cells)) | shared
        if "NAME" in row:
            row["NAMES"] = row.pop("NAME")
        out.append(("container", *(row.get(c) for c in DOCKER_COLUMNS)))
    return out


DECODERS = {
    "pytest": decode_pytest,
    "unittest": decode_unittest,
    "jest": decode_jest,
    "mypy": decode_mypy,
    "diff": decode_diff,
    "status": decode_status,
    "grep": decode_grep,
    "paths": decode_paths,
    "tsc": decode_tsc,
    "gcc": decode_gcc,
    "gobuild": decode_gobuild,
    "cargo": decode_cargo,
    "gotest": decode_gotest,
    "terraform": decode_terraform,
    "describe": decode_describe,
    "docker": decode_docker,
}

_FOOTER = re.compile(r"… \d+ (?:more lines|bytes cut|paths): tokensaver recall (\S+)")


def decode(fmt, view, code=0, recall_id=""):
    """Rebuild records from the text the agent receives."""
    lines = view.removesuffix("\n").split("\n")
    if recall_id:
        # Only TokenSaver's own trailer is removed, from the end.
        status = lines[-1] if lines else ""
        if status.startswith("tokensaver: exit ") and lines.pop() != (
            f"tokensaver: exit {code}"
        ):
            raise Undecodable("exit status differs from the command's")
        footer = _FOOTER.fullmatch(lines[-1]) if lines else None
        if not footer or footer[1] != recall_id:
            raise Undecodable("reduced view lacks its recall line")
        lines.pop()
    try:
        lines = list(measure.expand("\n".join(lines)))
    except (ValueError, StopIteration) as error:
        raise Undecodable(f"bad repeat block: {error}") from error
    return DECODERS[fmt](lines)


def canonical(items):
    return [json.dumps(item, ensure_ascii=False) for item in items]


def compare_records(expected, decoded):
    """Return the exact differences, or an empty dict for an identical list."""
    want, got = canonical(expected), canonical(decoded)
    if want == got:
        return {}
    missing = list((Counter(want) - Counter(got)).elements())
    unexpected = list((Counter(got) - Counter(want)).elements())
    first = next(
        (i for i, (a, b) in enumerate(zip(want, got)) if a != b),
        min(len(want), len(got)),
    )
    return {
        "missing": len(missing),
        "unexpected": len(unexpected),
        "reordered_only": not missing and not unexpected,
        "first_difference": first,
        "missing_sample": missing[:3],
        "unexpected_sample": unexpected[:3],
    }


def check(case, view, recall_id=""):
    try:
        decoded = decode(case["format"], view, case["exit"], recall_id)
    except Undecodable as error:
        return {"undecodable": str(error)}
    return compare_records(case["expected"], decoded)


def replay(binary, inputs):
    sent = "".join(
        json.dumps({k: c[k] for k in ("argv", "exit", "raw")}) + "\n" for c in inputs
    )
    with tempfile.TemporaryDirectory() as home:
        out = subprocess.run(
            [str(binary)],
            input=sent,
            env=dict(os.environ, HOME=home, TOKENSAVER_ANALYTICS="off"),
            check=True,
            text=True,
            capture_output=True,
            timeout=120,
        ).stdout.splitlines()
    return [json.loads(line) for line in out]


def evaluate(binary, inputs):
    rows = []
    for item, result in zip(inputs, replay(binary, inputs), strict=True):
        raw = holdout.baseline(item)
        view, recall_id = result["result"], ""
        if result["id"]:
            if result["recalled"] != hashlib.sha256(raw.encode()).hexdigest():
                raise ValueError("recall differs: " + item["name"])
            # The identifier is random; record a fixed stand-in.
            view = view.replace(result["id"], "a193bf724de0")
            if view != raw:
                recall_id = "a193bf724de0"
        loss = check(item, view, recall_id)
        rows.append(
            {
                "name": item["name"],
                "format": item["format"],
                "sha256": hashlib.sha256(item["raw"].encode()).hexdigest(),
                "expected_records": len(item["expected"]),
                "expected_sha256": hashlib.sha256(
                    "\n".join(canonical(item["expected"])).encode()
                ).hexdigest(),
                "path": "guard"
                if result["guarded"]
                else "raw"
                if view == raw
                else result["filter"],
                "raw_bytes": len(raw.encode()),
                "view_bytes": len(view.encode()),
                "complete": not loss,
                "loss": loss,
            }
        )
    return rows


def record(binary):
    rows = evaluate(binary, cases())
    return {
        "version": 1,
        "replay_sha256": hashlib.sha256(Path(binary).read_bytes()).hexdigest(),
        "source_sha256": replay_sources.digest(),
        "totals": {
            "cases": len(rows),
            "complete": sum(r["complete"] for r in rows),
            "cases_with_losses": sum(not r["complete"] for r in rows),
        },
        "rows": rows,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--replay", required=True, help="freshly built replay binary")
    result = record(parser.parse_args().replay)
    print(json.dumps(result, indent=1, ensure_ascii=False))
