"""Compare native editing with local proposal rendering on temporary projects.

Linux only. Default verifies broken and reference fixtures offline. --run
uses eight logged-in CLI sessions, including four with native edit tools.
Only the temporary fixture is available to the isolated test runtime.
"""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path
from typing import NamedTuple

from cli_path import DEFAULT_BINARY
import repairs
import sessions
from opencode import run as opencode_run


class Edit(NamedTuple):
    filename: str
    source: str
    before: str
    after: str


class Case(NamedTuple):
    name: str
    agent: str
    first: bool
    goal: str
    edits: tuple
    test: str


CASES = (
    Case(
        "shipping",
        "codex",
        False,
        "Make standard delivery free starting at exactly 5000 cents. "
        "Keep express pricing unchanged. The cart should report the number of cents "
        "still needed for free standard delivery, never a negative value. "
        "Use the existing shared threshold.",
        (
            Edit(
                "delivery.py",
                """FREE_AT = 5000


def price(subtotal, express=False):
    if express:
        return 1200
    return 0 if subtotal > FREE_AT else 450
""",
                "    return 0 if subtotal > FREE_AT else 450",
                "    return 0 if subtotal >= FREE_AT else 450",
            ),
            Edit(
                "cart.py",
                """from delivery import FREE_AT, price


def checkout(subtotal, express=False):
    fee = price(subtotal, express)
    return {"total": subtotal + fee, "remaining": FREE_AT - subtotal}
""",
                '    return {"total": subtotal + fee, "remaining": FREE_AT - subtotal}',
                '    return {"total": subtotal + fee, "remaining": max(0, FREE_AT - subtotal)}',
            ),
        ),
        """from cart import checkout
for n in [0, 1, 4999, 5000, 5001, 10000]:
    for fast in [False, True]:
        assert checkout(n, fast) == dict(total=n+(1200 if fast else 450 if n<5000 else 0),remaining=max(5000-n,0))
""",
    ),
    Case(
        "retry",
        "claude",
        True,
        "Respect an explicit zero delay. Use the default only for null or missing values. "
        "The scheduler takes milliseconds, but options and the default are in seconds. "
        "Convert exactly once, keep fractional precision and still reject negatives.",
        (
            Edit(
                "options.js",
                """const defaultSeconds = 2;
exports.delay = function(options) {
  const seconds = options.delay || defaultSeconds;
  if (seconds < 0) throw new RangeError("negative delay");
  return seconds;
};
""",
                "  const seconds = options.delay || defaultSeconds;",
                "  const seconds = options.delay ?? defaultSeconds;",
            ),
            Edit(
                "retry.js",
                """const { delay } = require("./options");

exports.retry = function(action, options, schedule) {
  return schedule(action, delay(options));
};
""",
                "  return schedule(action, delay(options));",
                "  return schedule(action, delay(options) * 1000);",
            ),
        ),
        """const assert = require('node:assert/strict');
const { retry } = require('./retry');
const { delay } = require('./options');
const fn = () => {};
for (const [o, n] of [[{},2],[{delay:null},2],[{delay:0},0],[{delay:0.125},0.125],[{delay:11},11]]) {
  assert.equal(delay(o), n);
  assert.equal(retry(fn, o, (g,t) => {assert.equal(g,fn);return t;}), 1000*n);
}
assert.throws(() => retry(fn, {delay:-1}, ()=>{}), RangeError);
""",
    ),
    Case(
        "labels",
        "claude",
        False,
        "Make label lookup and storage agree. Strip outer whitespace and use Unicode "
        "case folding on both paths. Keep the first occurrence and ignore blank labels. "
        "Keep exact matches only and preserve insertion order.",
        (
            Edit(
                "labels.py",
                """def collect(labels):
    result = []
    for label in labels:
        key = label.lower()
        if key not in result:
            result.append(key)
    return result
""",
                "        key = label.lower()\n        if key not in result:",
                "        key = label.strip().casefold()\n        if key and key not in result:",
            ),
            Edit(
                "lookup.py",
                """from labels import collect


def contains(labels, query):
    return query in collect(labels)
""",
                "    return query in collect(labels)",
                "    return query.strip().casefold() in collect(labels)",
            ),
        ),
        """from labels import collect
from lookup import contains
xs = [" Zoo ", "Straße", "", "  ", "zoo", "STRASSE", "a b", "a  b"]
assert collect(xs) == ["zoo","strasse","a b","a  b"]
assert collect([]) == []
for q in ["zoo"," Zoo\t","  Straße ","strasse", "A B", "A  B"]:
    assert contains(xs,q) is True
for q in ["z","  ","stras","ab"]:
    assert contains(xs,q) is False
""",
    ),
    Case(
        "pagination",
        "codex",
        True,
        "Fix pagination. Page numbers are one-based and offsets are zero-based. "
        "Invalid page numbers must still throw. Empty results have zero pages, and "
        "a partially filled final page counts as one page. Preserve the public API.",
        (
            Edit(
                "Page.php",
                """<?php
function pageOffset(int $page, int $size): int {
    if ($page < 1) throw new InvalidArgumentException();
    return $page * $size;
}
""",
                "    return $page * $size;",
                "    return ($page - 1) * $size;",
            ),
            Edit(
                "Results.php",
                """<?php
require_once __DIR__ . '/Page.php';

function pageCount(int $total, int $size): int {
    return intdiv($total, $size);
}
""",
                "    return intdiv($total, $size);",
                "    return intdiv($total + $size - 1, $size);",
            ),
        ),
        """<?php
require_once 'Results.php';
foreach ([1, 2, 7, 100] as $size) {
    foreach ([0, 1, 3, 7, 8, 100, 401] as $n) {
        if (pageCount($n,$size) !== (int)ceil($n / $size)) exit(11);
        if ($n && pageOffset($n,$size) !== ($n-1)*$size) exit(12);
    }
}
try { pageOffset(0, 5); exit(13); } catch (InvalidArgumentException $e) {}
""",
    ),
)


# Kept separate from the short paired runs. The six modules represent
# persistence, input, business logic and consumers of the same changed field.
MIGRATION = Case(
    "migration",
    "codex",
    False,
    "Migrate the internal job representation from timeout_seconds to timeout_ms "
    "(whole milliseconds). Public API, legacy storage, and CLI still use integer "
    "seconds. Preserve their exact field names, defaults and types. Zero means "
    "no timeout. The scheduler already takes milliseconds. The age passed to "
    "expired() is still in seconds. Keep all public function signatures unchanged.",
    (
        Edit(
            "api.py",
            """def submit(payload):
    return {"id": payload["id"], "timeout_seconds": payload.get("timeout", 30)}
""",
            '    return {"id": payload["id"], "timeout_seconds": payload.get("timeout", 30)}',
            '    return {"id": payload["id"], "timeout_ms": payload.get("timeout", 30) * 1000}',
        ),
        Edit(
            "legacy.py",
            """def decode(row):
    return {"id": row[0], "timeout_seconds": int(row[1])}


def encode(job):
    return (job["id"], str(job["timeout_seconds"]))
""",
            '    return {"id": row[0], "timeout_seconds": int(row[1])}\n\n\ndef encode(job):\n    return (job["id"], str(job["timeout_seconds"]))',
            '    return {"id": row[0], "timeout_ms": int(row[1]) * 1000}\n\n\ndef encode(job):\n    return (job["id"], str(job["timeout_ms"] // 1000))',
        ),
        Edit(
            "view.py",
            """def response(job):
    return {"id": job["id"], "timeout": job["timeout_seconds"]}
""",
            '    return {"id": job["id"], "timeout": job["timeout_seconds"]}',
            '    return {"id": job["id"], "timeout": job["timeout_ms"] // 1000}',
        ),
        Edit(
            "console.py",
            """def describe(job):
    seconds = job["timeout_seconds"]
    return f"{job['id']}: {seconds}s" if seconds else f"{job['id']}: disabled"
""",
            '    seconds = job["timeout_seconds"]',
            '    seconds = job["timeout_ms"] // 1000',
        ),
        Edit(
            "runner.py",
            """def arm(job, schedule):
    delay = 1000 * job["timeout_seconds"]
    if delay:
        return schedule(job["id"], delay)
""",
            '    delay = 1000 * job["timeout_seconds"]',
            '    delay = job["timeout_ms"]',
        ),
        Edit(
            "limits.py",
            """def expired(job, age):
    limit = job["timeout_seconds"]
    return limit > 0 and age >= limit
""",
            '    limit = job["timeout_seconds"]',
            '    limit = job["timeout_ms"] // 1000',
        ),
    ),
    """from api import submit
from legacy import decode, encode
from view import response
from console import describe
from runner import arm
from limits import expired
assert submit({"id":"A"}) == {"id":"A","timeout_ms":30000}
for value in [0, 1, 7, 30, 999, 9007199254740993]:
    data = {"id":"Q", "timeout":value}
    row = ("Q", str(value))
    job = {"id":"Q", "timeout_ms":1000*value}
    assert submit(data) == decode(row) == job
    assert type(submit(data)["timeout_ms"]) is int
    assert response(job) == data and type(response(job)["timeout"]) is int
    assert encode(job) == row
    assert describe(job) == ("Q: " + str(value) + "s" if value else "Q: disabled")
    recorded = []
    assert arm(job, lambda key, ms: recorded.append((key, ms)) or 1) == (1 if value else None)
    assert recorded == ([("Q",1000*value)] if value else [])
    for age in [0, value-1, value, value+1]:
        assert expired(job,age) is (value > 0 and age >= value)
""",
)


def expected_files(root, case):
    targets = {edit.filename for edit in case.edits}
    return {file.name for file in root.iterdir()} == targets and not any(
        file.is_symlink() or not file.is_file() or file.stat().st_size > 32768
        for file in root.iterdir()
    )


def _sandbox_command(root, runtime):
    return [
        "bwrap",
        "--unshare-all",
        "--die-with-parent",
        "--new-session",
        "--ro-bind",
        "/usr",
        "/usr",
        "--symlink",
        "usr/lib",
        "/lib",
        "--symlink",
        "usr/lib",
        "/lib64",
        "--proc",
        "/proc",
        "--dev",
        "/dev",
        "--ro-bind",
        str(root),
        "/work",
        "--chdir",
        "/work",
        "--clearenv",
        "--setenv",
        "PATH",
        "/usr/bin",
        "--",
        *runtime,
    ]


def verify(root, case):
    # Never launch candidate code on the host or give it a writable project.
    if not expected_files(root, case):
        return False
    lang = case.edits[0].filename.split(".")[-1]
    runtime = {"py": ["python3", "-B", "-"], "php": ["php", "-n"], "js": ["node", "-"]}[
        lang
    ]
    try:
        p = subprocess.run(
            _sandbox_command(root, runtime),
            input=case.test.encode(),
            check=False,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=10,
        )
    except subprocess.TimeoutExpired:
        return False
    return p.returncode == 0


def verify_diagnostic(root, case, line_labels):
    """Return a fixed invariant label for the first sandbox test failure."""
    if not expected_files(root, case):
        return "TEST_FIXTURE"
    if not case.edits[0].filename.endswith(".py"):
        return "TEST_DIAGNOSTIC"
    labels = {line: str(label) for line, label in line_labels.items()}
    if any(
        not label.isupper() or not label.replace("_", "").isalnum()
        for label in labels.values()
    ):
        return "TEST_DIAGNOSTIC"
    ordered = {label: i for i, label in enumerate(dict.fromkeys(labels.values()))}
    codes = {80 + i: label for label, i in ordered.items()}
    probe = _sandbox_command(root, ["python3", "-B", "-c", "pass"])
    try:
        available = subprocess.run(
            probe,
            check=False,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=10,
        )
    except (subprocess.TimeoutExpired, OSError):
        return "TEST_SANDBOX"
    if available.returncode:
        return "TEST_SANDBOX"
    wrapper = (
        "import sys\n"
        "labels = " + repr(labels) + "\n"
        "source = " + repr(case.test) + "\n"
        "try:\n"
        "    exec(compile(source, 'behavior_test.py', 'exec'), {'__name__': '__main__'})\n"
        "except BaseException as error:\n"
        "    tb = error.__traceback__\n"
        "    test_line = None\n"
        "    while tb is not None:\n"
        "        if tb.tb_frame.f_code.co_filename == 'behavior_test.py':\n"
        "            test_line = tb.tb_lineno\n"
        "        tb = tb.tb_next\n"
        "    label = labels.get(test_line, 'TEST_IMPORT_OR_SYNTAX')\n"
        "    sys.exit(" + repr(ordered) + ".get(label, 79) + 80)\n"
    )
    command = _sandbox_command(root, ["python3", "-B", "-c", wrapper])
    try:
        result = subprocess.run(
            command,
            check=False,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=10,
        )
    except subprocess.TimeoutExpired:
        return "TEST_TIMEOUT"
    except OSError:
        return "TEST_SANDBOX"
    if result.returncode == 0:
        return None
    return codes.get(result.returncode, "TEST_IMPORT_OR_SYNTAX")


def task_for(case):
    return (
        case.goal
        + " Change only "
        + " and ".join(e.filename for e in case.edits)
        + ". Keep unrelated behavior intact. No network or test commands. An independent harness runs the tests."
    )


def pipeline(binary, root, home, case, reply=None, *, numbered=False):
    flags = ["prompt", "--task", task_for(case)] if reply is None else ["diff"]
    if numbered:
        flags.append("--numbered")
    p = subprocess.run(
        [str(binary), "patch", *flags, *[e.filename for e in case.edits]],
        cwd=root,
        env=sessions.isolated_env(home),
        input=reply,
        text=True,
        capture_output=True,
        check=False,
        timeout=15,
    )
    if p.returncode:
        return None
    if reply is None:
        return p.stdout
    for flags in (["--check"], []):
        git = subprocess.run(
            ["git", "apply", *flags, "-"],
            cwd=root,
            env={**sessions.isolated_env(home), "GIT_CONFIG_NOSYSTEM": "1"},
            input=p.stdout,
            text=True,
            capture_output=True,
            check=False,
            timeout=10,
        )
        if git.returncode:
            return None
    return p.stdout


def check_catalog():
    model = repairs.FREE
    if not model.startswith("opencode/") or not model.endswith("-free"):
        raise ValueError("free OpenCode model required")
    with tempfile.TemporaryDirectory(prefix="ts-free-catalog-") as tmp:
        names = subprocess.check_output(
            ["opencode", "models", "--standalone"],
            cwd=tmp,
            env=sessions.isolated_env(Path(tmp)),
            text=True,
            timeout=60,
        )
    if model not in names.splitlines():
        raise ValueError("free model missing")


def invoke_free(root, home, prompt, prepared):
    model = repairs.FREE
    env = sessions.isolated_env(home)
    config = Path(env["XDG_CONFIG_HOME"]) / "opencode" / "opencode.json"
    config.parent.mkdir(parents=True, exist_ok=True)
    config.write_text(
        json.dumps(
            {
                "permission": {
                    "edit": "deny" if prepared else "allow",
                    "bash": "deny",
                    "external_directory": "deny",
                    "webfetch": "deny",
                    "websearch": "deny",
                }
            }
        )
    )
    result = opencode_run(root, model, prompt, env=env)
    if result["reported_cost"] != 0:
        raise ValueError("unexpected nonzero cost")
    n = result["input_including_cache"]
    return {
        "answer": result["answer"],
        "tools": [call[0] for call in result["calls"]],
        "input": n,
        "output": result["output"],
        "reasoning": result["reasoning"],
        "total": n + result["output"] + result["reasoning"],
        "usd": 0,
    }


def trial(binary, case, prepared, live, *, client_call=None):
    with tempfile.TemporaryDirectory(prefix="ts-edit-trial-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        for e in case.edits:
            (root / e.filename).write_text(e.source)
        fixture = repairs.digest(root)
        prompt = pipeline(binary, root, home, case)
        if not prompt or verify(root, case):
            raise ValueError("expected failing fixture and valid prompt")
        if not live:
            base = json.loads(
                prompt.split("Return only a JSON array ")[1].split(". Copy")[0]
            )[0]
            proposal = json.dumps(
                [
                    base,
                    *[
                        [i, e.before.splitlines(), e.after.splitlines()]
                        for i, e in enumerate(case.edits, 1)
                    ],
                ]
            )
            if not pipeline(binary, root, home, case, proposal) or not verify(
                root, case
            ):
                raise ValueError(
                    "reference failed, check Linux bubblewrap, runtimes and patch command: "
                    + case.name
                )
            return {"case": case.name, "fixture": fixture, "reference": True}
        if not prepared:
            prompt = task_for(case) + " Edit the files in place and reply briefly."
        effort = "medium" if case.agent == "codex" else "low"
        if case.agent == "opencode":
            effort = None
            usage = invoke_free(root, home, prompt, prepared)
        else:
            usage = (client_call or repairs.invoke)(
                case.agent,
                root,
                home,
                None,
                prompt,
                False,
                pipe=True,
                effort=effort,
                edit=not prepared,
            )
        reply = usage.pop("answer")
        applied = expected_files(root, case) and (
            repairs.digest(root) != fixture
            if not prepared
            else (
                repairs.digest(root) == fixture
                and bool(pipeline(binary, root, home, case, reply))
            )
        )
        return dict(
            usage,
            case=case.name,
            fixture=fixture,
            agent=case.agent,
            model=repairs.MODELS[case.agent],
            effort=effort,
            enabled=prepared,
            applied=applied,
            passed=applied and verify(root, case),
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--run", action="store_true")
    parser.add_argument(
        "--prepared-only",
        action="store_true",
        help="with --run, recheck just the proposal arm",
    )
    parser.add_argument(
        "--opencode",
        action="store_true",
        help="with --run, use only the checked free OpenCode model",
    )
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument(
        "--case", choices=[c.name for c in (*CASES, MIGRATION)], action="append"
    )
    args = parser.parse_args()
    if (args.opencode or args.prepared_only) and not args.run:
        parser.error("--opencode and --prepared-only require --run")
    if args.opencode:
        check_catalog()
    for case in (*CASES, MIGRATION) if args.case else CASES:
        if args.case and case.name not in args.case:
            continue
        binary = args.binary.resolve()
        if args.opencode:
            case = case._replace(agent="opencode")
        check = trial(binary, case, True, False)
        if not args.run:
            print(json.dumps(check), flush=True)
        else:
            for enabled in (
                (True,) if args.prepared_only else (case.first, not case.first)
            ):
                print(json.dumps(trial(binary, case, enabled, True)), flush=True)


if __name__ == "__main__":
    main()
