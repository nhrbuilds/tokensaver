"""Paired free-choice OpenCode tasks. Only --run sends prompts."""

import argparse
import ast
import concurrent.futures
import json
import os
import random
import re
import stat
import subprocess
import tempfile
import time
from functools import cache
from pathlib import Path

from cli_path import DEFAULT_BINARY
import provenance
import telemetry
from opencode import run


def isolated_env(home):
    return {
        "PATH": os.environ["PATH"],
        "HOME": str(home),
        "XDG_CONFIG_HOME": str(home / "config"),
        "XDG_DATA_HOME": str(home / "data"),
        "XDG_STATE_HOME": str(home / "state"),
        "XDG_CACHE_HOME": str(home / "cache"),
        "OPENCODE_DISABLE_AUTOUPDATE": "1",
        "TOKENSAVER_ANALYTICS": "on",
        "LANG": "C.UTF-8",
    }


def clean_answer(answer):
    text = answer.strip()
    fence = chr(96) * 3
    if text.startswith(fence) and text.endswith(fence):
        _, _, text = text[:-3].partition("\n")
    return text.strip().strip(chr(96)).strip()


ANSWER_LIMIT = 2000
# Deliberately broad: a recording loses one answer rather than keep a secret.
CREDENTIAL = re.compile(
    r"(?i)-----BEGIN|bearer\s+\S{8}|(?:password|passwd|secret|api[_-]?key|token)"
    r"[\"']?\s*[:=]\s*\S|://[^/\s]*:[^/\s]*@|AKIA[0-9A-Z]{16}|[A-Za-z0-9_+/=-]{32}"
)


def keep_answer(answer):
    """Return the text a synthetic recording stores for a model's answer."""
    if CREDENTIAL.search(answer):
        return "[withheld: looks like a credential]"
    return answer[:ANSWER_LIMIT]


def grade(answer, expected):
    # Permit the verbatim compiler message, but reject extra locations or diagnoses.
    text = clean_answer(answer)
    if text == expected:
        return True
    if expected.count(":") != 2:
        return False
    loc, code = expected.split()
    return bool(
        re.fullmatch(
            re.escape(loc)
            + r":? (?:error )?"
            + re.escape(code)
            + r"(?:: invalid reference)?",
            text,
        )
    )


MODELS = ("opencode/mimo-v2.6-flash-free", "opencode/deepseek-v4.1-flash-free")
SCHEDULE_SEED = 8124
ENABLED_HINT = (
    " Native tools are fine. Optional: execute with return await tools.tokensaver.condense(args). "
    "Use read(path,match), batch(files), symbols(name,source), refs(name), json(path,pointer)."
)
PROMPT_SUFFIX = " Do not modify files or run commands."
BENCHMARK_FILES = (
    "cli_path.py",
    "sessions.py",
    "compare.py",
    "measure.py",
    "provenance.py",
    "opencode.py",
    "telemetry.py",
    "requirements.txt",
)
# Fixed denominator. Each family is weighted equally in the coverage metric.
FAMILIES = (
    ("test-fix",) * 4
    + ("build",) * 4
    + ("logs",) * 2
    + ("diff",) * 2
    + tuple(
        name
        for name in (
            "navigation",
            "refactor",
            "configuration",
            "docs",
            "implementation",
            "small-file",
        )
        for _ in range(2)
    )
)
TASKS = range(len(FAMILIES))
EDITS = [
    (
        "subtotal",
        "count * (price + fee)",
        "charge fee once per order",
        "count * price + fee",
    ),
    (
        "discount",
        "price * count + fee",
        "subtract a single coupon fee from the order total",
        "count * price - fee",
    ),
    (
        "average",
        "price + fee // count",
        "floor divide the sum of price and fee by count",
        "(price + fee) // count",
    ),
    (
        "balance",
        "(price - fee) * count",
        "subtract count times fee from the starting price",
        "price - count * fee",
    ),
]


# A fixed, side-effect-free arithmetic interpreter checks proposed edits.
def calculate(node, env):
    if isinstance(node, ast.Name):
        return env[node.id]
    if isinstance(node, ast.BinOp):
        a, b = calculate(node.left, env), calculate(node.right, env)
        return {
            ast.Add: int.__add__,
            ast.Sub: int.__sub__,
            ast.Mult: int.__mul__,
            ast.FloorDiv: int.__floordiv__,
        }[type(node.op)](a, b)
    raise ValueError("unexpected expression")


def check_edit(path, source, answer, expected):
    match = re.fullmatch(r"return ([a-z +*/()\-]{1,128})", clean_answer(answer))
    if not match:
        return False
    path.write_text(source.replace("return BUG", "return " + match[1]))
    tree = ast.parse(path.read_text())
    compile(tree, str(path), "exec")
    expr = tree.body[0].body[0].value
    oracle = ast.parse(expected, mode="eval").body
    for count in (1, 2, 5, 17):
        for price, fee in ((23, 4), (1, 0), (0, 3), (42, 9)):
            env = {"count": count, "price": price, "fee": fee}
            if calculate(expr, env) != calculate(oracle, env):
                return False
    return True


def project_task(root, i):
    """Additional workflows include controls where native tools should win."""
    variant = i % 2
    family = FAMILIES[i]
    if family == "navigation":
        name = ("loadProfile", "readCart")[variant]
        distractors = "".join(
            f"function unit{k}() {{ return {k}; }}\n" for k in range(160)
        )
        status = (409, 422)[variant]
        default = ("guest", "empty")[variant]
        (root / "client.ts").write_text(
            distractors + f"export function {name}(status: number) {{\n"
            f'  if (status === {status}) return "{default}";\n  return "ok";\n}}\n'
            + distractors.replace("unit", "extra")
        )
        query = f"In client.ts what status and fallback string does {name} handle?"
        want = f"{status} {default}"
    elif family == "refactor":
        name = ("sendReceipt", "sendNotice")[variant]
        callers = (("submit", "retry"), ("accept", "close"))[variant]
        (root / "api.go").write_text(f"package app\nfunc {name}() {{}}\n")
        for k, fn in enumerate(callers):
            body = "\n".join(f"func helper{k}_{j}() {{}}" for j in range(80))
            (root / f"part{k}.go").write_text(
                f"package app\n{body}\nfunc {fn}() {{ {name}() }}\n"
            )
        (root / "notes.go").write_text(
            f"package app\n// {name}() is moving\nfunc skip() {{}}\n"
        )
        query = f"Before renaming {name}, which two Go functions call it? List by filename order."
        want = " ".join(callers)
    elif family == "configuration":
        env = ("preview", "prod")[variant]
        limit = (212, 53)[variant]
        settings = {f"worker_{k}": {"limit": k, "region": "nl"} for k in range(240)}
        settings[env] = {"limit": limit, "region": "se"}
        (root / "config.json").write_text(json.dumps({"workers": settings}))
        query = f"What are workers.{env} limit and region in config.json?"
        want = f"{limit} se"
    elif family == "docs":
        topic = ("archive", "restore")[variant]
        code = ("retry", "pause")[variant]
        lines = [
            f"## Mode {k}\nUse worker {k} to import pending rows." for k in range(150)
        ]
        lines[77] = (
            f"## {topic.title()}\nOn HTTP 409 use {code} with a 15 second delay."
        )
        (root / "guide.md").write_text("\n".join(lines))
        query = (
            f"In guide.md for {topic}, what action and delay in seconds apply to 409?"
        )
        want = f"{code} 15"
    elif family == "implementation":
        label, expected = (
            ("priority", "price * count + fee"),
            ("sale", "(price - fee) * count"),
        )[variant]
        language = (
            "charge fee once per order in addition to total price",
            "subtract fee from each item's price before multiplying by count",
        )[variant]
        source = f"def {label}(count, price, fee):\n    return BUG\n"
        path = root / "billing.py"
        path.write_text(source.replace("return BUG", "pass"))
        (root / "rules.md").write_text(
            f"Priority and sale are separate plans.\n{label}: {language}."
        )
        return (
            (
                f"Implement {label} in billing.py using rules.md. Return only the Python return statement "
                "using existing variables and integer arithmetic."
            ),
            lambda answer: check_edit(path, source, answer, expected),
            lambda answer: (
                answer.strip().startswith("return ") and "\n" not in answer.strip()
            ),
        )
    else:
        want = ("dark 9", "light 6")[variant]
        mode, size = want.split()
        (root / "theme.ini").write_text(f"mode={mode}\nsize={size}\n")
        query = "Read theme.ini. What are mode and size?"
    return (
        query + " Reply with the two fields separated by one space, no labels.",
        lambda answer: grade(answer, want),
        lambda answer: answer.strip() == want,
    )


def task(root, i):
    if i >= 12:
        return project_task(root, i)
    lines = [f"INFO module {k} finished successfully" for k in range(750)]
    if i < 4:
        name, bug, spec, expected = EDITS[i]
        source = f"def {name}(count, price, fee):\n    return BUG\n"
        path = root / "billing.py"
        path.write_text(source.replace("BUG", bug))
        lines[298 + i * 54] = (
            f"FAILED test_{name} at billing.py:2 — requirement: {spec}"
        )
        (root / "tests.log").write_text("\n".join(lines))
        return (
            (
                "Diagnose the failure in tests.log using billing.py. Return only the corrected "
                "Python return statement using existing variables and integer arithmetic."
            ),
            lambda answer: check_edit(path, source, answer, expected),
            lambda answer: (
                answer.strip().startswith("return ") and "\n" not in answer.strip()
            ),
        )
    if i < 8:
        loc = ["app.ts:48:5", "lib.rs:18:7", "store.go:27:3", "App.cs:38:12"][i - 4]
        code = ["TS2322", "E0308", "undefined", "CS0103"][i - 4]
        lines[152 + i * 53] = f"{loc}: error {code}: invalid reference"
        lines[21] = "WARN retrying dependency download"
        filename, query, want = (
            "build.log",
            "first compiler error location and code",
            f"{loc} {code}",
        )
    elif i < 10:
        want = ["billing 503", "warehouse 429"][i - 8]
        lines[349] = "ERROR upstream " + want
        lines[451] = "ERROR upstream fallback 504"
        filename, query = "api.log", "first upstream error's service and numeric status"
    else:
        want = ["limit 42", "workers 12"][i - 10]
        key, val = want.split()
        lines = [
            "diff --git a/cache.lock b/cache.lock",
            "--- a/cache.lock",
            "+++ b/cache.lock",
            "@@ -0,0 +1,750 @@",
        ] + [f"+item-{k}=v1.3.{k}" for k in range(750)]
        lines.extend(
            [
                "diff --git a/app.ini b/app.ini",
                "--- a/app.ini",
                "+++ b/app.ini",
                "@@ -1 +1 @@",
                "-" + key + "=4",
                "+" + key + "=" + val,
            ]
        )
        filename, query = "patch.diff", "changed app.ini key and new value"
    (root / filename).write_text("\n".join(lines) + "\n")
    return (
        (
            f"Inspect {filename}. Report the {query}. Reply with the two fields separated "
            "by one space, no labels."
        ),
        lambda answer: grade(answer, want),
        lambda answer: answer.strip() == want,
    )


def build_prompt(question, enabled):
    return question + (ENABLED_HINT if enabled else "") + PROMPT_SUFFIX


@cache
def task_signature(i):
    """Return a task's base prompt and generated fixture digest."""
    with tempfile.TemporaryDirectory(prefix="ts-fixture-") as tmp:
        root = Path(tmp)
        question, _, _ = task(root, i)
        return question, provenance.fixture_digest(root, question)


def expected_provenance(i, enabled):
    question, fixture = task_signature(i)
    return fixture, provenance.text_digest(build_prompt(question, enabled))


def benchmark_sha256():
    base = Path(__file__).resolve().parent
    return provenance.benchmark_digest(base / name for name in BENCHMARK_FILES)


def benchmark_configuration():
    return {
        "models": list(MODELS),
        "families": list(FAMILIES),
        "tasks": len(TASKS),
        "repeats": 3,
        "schedule_seed": SCHEDULE_SEED,
        "enabled_hint": ENABLED_HINT,
        "prompt_suffix": PROMPT_SUFFIX,
        "environment": {
            "OPENCODE_DISABLE_AUTOUPDATE": "1",
            "TOKENSAVER_ANALYTICS": "on",
            "LANG": "C.UTF-8",
        },
    }


def configuration_sha256():
    return provenance.configuration_digest(benchmark_configuration())


def client_version(env, home):
    output = subprocess.check_output(
        ["opencode", "--version"], env=env, cwd=home, text=True, timeout=30
    )
    lines = [line.strip() for line in output.splitlines() if line.strip()]
    if not lines:
        raise SystemExit("OpenCode version unavailable")
    return lines[0]


def benchmark_provenance(binary, env, home):
    return provenance.study_provenance(
        run_id=provenance.new_run_id(),
        git_commit=provenance.git_commit(Path(__file__).resolve().parents[1]),
        binary_sha256=provenance.sha256_file(binary),
        benchmark_sha256=benchmark_sha256(),
        configuration_sha256=configuration_sha256(),
        client_version=client_version(env, home),
    )


def project_usage(binary, root, env):
    """Return the project's totals with failure categories and repeats.

    "failures" maps each fixed category to its count. Categories never carry
    message text, so a saved record cannot hold file contents.
    """
    report = subprocess.check_output(
        [
            str(binary),
            "analytics",
            "--period",
            "all",
            "--by",
            "error",
            "--root",
            str(root),
            "--json",
        ],
        env=env,
        cwd=root,
        text=True,
        timeout=15,
    )
    rows = json.loads(report)["rows"]
    usage = dict(rows[0])
    usage["failures"] = {r["label"]: r["calls"] for r in rows[1:] if r["label"] != "ok"}
    if sum(usage["failures"].values()) != usage["errors"]:
        raise ValueError("inconsistent failure categories")
    return usage


def project_state(root):
    """Snapshot a fixture tree without following links outside the root.

    Every path records its type and, for regular files, a content digest. A
    symlink records only its own target text; it is never traversed or read.
    """
    root = Path(root)
    state = {}

    def visit(path, prefix):
        try:
            with os.scandir(path) as entries:
                ordered = sorted(entries, key=lambda entry: entry.name)
        except OSError:
            state[prefix or "."] = ("unreadable", 0)
            return
        for entry in ordered:
            relative = f"{prefix}/{entry.name}" if prefix else entry.name
            try:
                mode = entry.stat(follow_symlinks=False).st_mode
            except OSError:
                state[relative] = ("missing", 0)
                continue
            if stat.S_ISLNK(mode):
                try:
                    state[relative] = ("symlink", os.readlink(entry.path))
                except OSError:
                    state[relative] = ("unreadable", 0)
            elif stat.S_ISDIR(mode):
                state[relative] = ("dir", 0)
                visit(Path(entry.path), relative)
            elif stat.S_ISREG(mode):
                try:
                    digest = provenance.sha256_file(entry.path)
                except OSError:
                    digest = "unreadable"
                state[relative] = ("file", digest)
            else:
                state[relative] = ("other", int(mode))

    visit(root, "")
    return state


def project_changes(before, after):
    """Relative paths whose type, link target or content changed or vanished."""
    return [
        path
        for path in sorted(set(before) | set(after))
        if before.get(path) != after.get(path)
    ]


def project_unverifiable(*states):
    """Relative paths that either snapshot could not read or determine.

    Such a path can compare equal in both snapshots, so equality proves nothing.
    """
    unknown = (("unreadable", 0), ("missing", 0), ("file", "unreadable"))
    return sorted(
        {path for state in states for path, seen in state.items() if seen in unknown}
    )


def record_integrity(record, before, after):
    """Store what the two snapshots prove. Return (changes, unverifiable)."""
    changes = project_changes(before, after)
    unverifiable = project_unverifiable(before, after)
    record["fixture_verified"] = not changes and not unverifiable
    record["fixture_changes"] = changes
    if unverifiable:
        record["fixture_unverifiable"] = unverifiable
    return changes, unverifiable


def trial(job, binary, env, study=None):
    model, i, repeat, enabled = job
    record = {
        "model": model,
        "family": FAMILIES[i],
        "task": i,
        "repeat": repeat,
        "enabled": enabled,
    }
    with tempfile.TemporaryDirectory(prefix="ts-session-") as tmp:
        root = Path(tmp)
        question, check, exact = task(root, i)
        prompt = build_prompt(question, enabled)
        if study is not None:
            record.update(
                study,
                fixture_sha256=provenance.fixture_digest(root, question),
                prompt_sha256=provenance.text_digest(prompt),
                timestamp=provenance.utc_timestamp(),
            )
        if enabled:
            (root / "opencode.json").write_text(
                json.dumps(
                    {
                        "mcp": {
                            "servers": {
                                "tokensaver": {
                                    "type": "local",
                                    "command": [
                                        str(binary),
                                        "serve",
                                        "--no-cache",
                                        "--inspect",
                                        "--root",
                                        tmp,
                                    ],
                                }
                            }
                        }
                    }
                )
            )
        before = project_state(root)
        start = time.monotonic()
        try:
            try:
                result = run(root, model, prompt, env=env)
            except Exception:
                record_integrity(record, before, project_state(root))
                raise
            changes, unverifiable = record_integrity(
                record, before, project_state(root)
            )
            answer = result.pop("answer")
            calls = result.pop("calls")
            record.update(
                result,
                calls=[x[:2] for x in calls],
                answer=keep_answer(answer),
            )
            # Verify work using the server's temporary per-project counters.
            # Seeing a tool name in generated JS is insufficient evidence.
            usage = project_usage(binary, root, env)
            record.update(telemetry.from_usage(usage))
            record["used_mcp"] = usage["calls"] > usage["errors"]
            record["format_ok"] = exact(answer)
            if unverifiable:
                # An unread path cannot be shown unchanged, so do not grade.
                record.update(passed=False, failure="fixture_unverified")
            elif changes:
                # Disqualify a tampered fixture while keeping usage and answer
                # details. Grading (which may legitimately edit billing.py) is
                # never run on a changed fixture.
                record.update(
                    passed=False,
                    failure="fixture_modified",
                    fixture_modified=True,
                )
            else:
                # check() may edit billing.py for edit-grading tasks; it runs
                # only after the fixture snapshot has already been compared.
                record["passed"] = check(answer)
        except (
            ValueError,
            SyntaxError,
            KeyError,
            ArithmeticError,
            RuntimeError,
            subprocess.SubprocessError,
        ) as err:
            reason = (
                "provider.free-limit"
                if str(err) == "provider.free-limit"
                else type(err).__name__
            )
            record.update(passed=False, failure=reason)
        record["seconds"] = round(time.monotonic() - start, 2)
    return record


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--run", action="store_true")
    p.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    p.add_argument("--workers", type=int, choices=range(1, 5), default=2)
    args = p.parse_args()
    if not args.run:
        return p.print_help()
    binary = args.binary.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="ts-profile-") as home:
        benchmark(binary, args.workers, Path(home))


def benchmark(binary, workers, home):
    env = isolated_env(home)
    catalog = subprocess.check_output(
        ["opencode", "models", "--standalone"], text=True, env=env, cwd=home, timeout=90
    ).splitlines()
    if not set(MODELS).issubset(catalog):
        raise SystemExit("Free models unavailable")
    study = benchmark_provenance(binary, env, home)
    rng = random.Random(SCHEDULE_SEED)
    pairs = [(m, i, r) for m in MODELS for i in TASKS for r in range(3)]
    rng.shuffle(pairs)
    jobs = [(*pair, flag) for pair in pairs for flag in rng.sample([False, True], 2)]
    failures = 0
    with concurrent.futures.ThreadPoolExecutor(workers) as pool:
        for start in range(0, len(jobs), workers):
            stop = None
            for row in pool.map(
                lambda j: trial(j, binary, env, study), jobs[start : start + workers]
            ):
                print(json.dumps(row), flush=True)
                failures = (
                    failures + 1 if row.get("failure") and "steps" not in row else 0
                )
                if row.get("reported_cost", 0) != 0:
                    stop = "Nonzero cost"
                elif row.get("failure") == "provider.free-limit":
                    stop = "Free model limit reached"
                elif failures >= 4:
                    stop = "Repeated provider failures"
            if stop:
                raise SystemExit(stop)


if __name__ == "__main__":
    main()
