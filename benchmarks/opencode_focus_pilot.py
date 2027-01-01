"""Small OpenCode diagnostic. Only --run sends the synthetic questions.

The default plan uses the free models and stops on any reported cost. With
--paid MODEL, every profile runs on both tasks with that model, repeated.
--budget is a client-side guard: it reserves room before each job and stops
immediately on an uncertain, missing or unexpected cost, but it cannot
interrupt a running session or guarantee a provider-side cap during an
in-flight request. Only a spending limit on the provider key is a hard cap.
"""

import argparse
import hashlib
import json
import os
import signal
import sqlite3
import subprocess
import sys
import tempfile
import time
import uuid
from contextlib import closing
from pathlib import Path

import budget as budget_rules
import opencode_focus as local
import repairs
import sessions
import telemetry

BUILD = (sessions.MODELS[1], 6)
FIX = (sessions.MODELS[0], 1)
JOBS = (
    (*BUILD, "optional"),
    (*BUILD, "native"),
    (*FIX, "native"),
    (*FIX, "optional"),
    (*BUILD, "preload"),
    (*FIX, "preload"),
    (*FIX, "focus"),
    (*BUILD, "focus"),
)
MODES = ("native", "optional", "preload", "focus")
TASKS = (BUILD[1], FIX[1])
# Dollars reserved for a job before any cost is known, and charged for a job
# that reports none. Above twice the largest SubQ session recorded.
RESERVE = 0.01
# A single job costing more than this means the estimate is wrong.
CEILING = 0.05


def plan(model, repeats, tasks=TASKS):
    """Interleave profiles so a stopped run still compares them."""
    return [
        (model, i, r, mode) for r in range(repeats) for i in tasks for mode in MODES
    ]


def trial(binary, env, model, i, mode, repeat=0, paid=False):
    if paid:
        if i not in sessions.TASKS or mode not in MODES:
            raise ValueError("unknown pilot job")
    elif (model, i, mode) not in JOBS or repeat:
        raise ValueError("unknown pilot job")
    if mode in ("native", "optional"):
        result = sessions.trial((model, i, repeat, mode == "optional"), binary, env)
        return dict(result, mode=mode)
    row = {
        "model": model,
        "family": sessions.FAMILIES[i],
        "task": i,
        "repeat": repeat,
        "mode": mode,
    }
    with tempfile.TemporaryDirectory(prefix="ts-live-") as tmp:
        root = Path(tmp)
        prompt, check, exact = sessions.task(root, i)
        cfg = local.config(binary, root, env, "focus")
        (root / "opencode.json").write_text(json.dumps(cfg))
        before = repairs.digest(root)
        start = time.monotonic()
        try:
            if mode == "preload":
                draft = local.preload(binary, root, env, prompt)
                evidence = local.evidence(draft, prompt)
                records = json.loads(
                    Path(__file__).with_name("opencode-preload.json").read_text()
                )
                expected = next(r for r in records["rows"] if r["task"] == i)
                if (
                    hashlib.sha256(evidence.encode()).hexdigest()
                    != expected["evidence_digest"]
                ):
                    raise ValueError("unexpected synthetic evidence")
                prompt = draft
            data = sessions.run(
                root,
                model,
                prompt + " Do not modify files or run commands.",
                env=env,
                focus=True,
            )
            answer = data.pop("answer")
            calls = data.pop("calls")
            row.update(
                data,
                calls=[x[:2] for x in calls],
                answer=sessions.keep_answer(answer),
            )
            if repairs.digest(root) != before:
                raise ValueError("fixture changed")
            usage = sessions.project_usage(binary, root, env)
            row.update(
                telemetry.from_usage(usage),
                format_ok=exact(answer),
                passed=check(answer),
            )
        except (
            ValueError,
            SyntaxError,
            KeyError,
            ArithmeticError,
            RuntimeError,
            TypeError,
            subprocess.SubprocessError,
        ) as err:
            row["failure"] = (
                "provider.free-limit"
                if str(err) == "provider.free-limit"
                else type(err).__name__
            )
        row["seconds"] = round(time.monotonic() - start, 2)
    return row


def run(binary, home):
    env = sessions.isolated_env(home)
    catalog = subprocess.check_output(
        ["opencode", "models", "--standalone"], env=env, cwd=home, text=True, timeout=90
    )
    if not set(sessions.MODELS) <= set(catalog.splitlines()):
        raise SystemExit("free models unavailable")
    for job in JOBS:
        row = trial(binary, env, *job)
        print(json.dumps(row), flush=True)
        if row.get("failure") or row.get("reported_cost") != 0:
            raise SystemExit("stopped on failure or unexpected cost")


def total(r):
    return budget_rules.total(r)


def check_run(rows, tasks, repeats, modes=None):
    """Reject rows that are not exactly one whole run.

    Stitched, partial or duplicated rows must not score. Recordings made
    before runs carried a binary digest and run ID are accepted as legacy
    only when no row has either.
    """
    jobs = [(r.get("task"), r.get("repeat"), r.get("mode")) for r in rows]
    want = {(i, n, m) for i in tasks for n in range(repeats) for m in modes or MODES}
    if len(jobs) != len(set(jobs)):
        raise ValueError("a job was recorded twice")
    if set(jobs) != want:
        raise ValueError("rows are not the whole planned run")
    if len(
        {("run_id" in r, "binary_sha256" in r) for r in rows}
        - {(True, True), (False, False)}
    ):
        raise ValueError("rows carry only part of their provenance")
    for field in ("model", "binary_sha256", "run_id"):
        values = {r.get(field) for r in rows}
        if len(values) != 1 or field == "model" and None in values:
            raise ValueError(f"rows do not share one {field}")


def summarize(rows):
    """Score a complete paid run per profile against native on the same job."""
    check_run(rows, TASKS, 3)
    if any(r.get("failure") for r in rows):
        raise ValueError("failed run")
    native = {(r["task"], r["repeat"]): total(r) for r in rows if r["mode"] == "native"}
    base = sum(native.values())
    if not native or base <= 0 or any(value <= 0 for value in native.values()):
        diagnostics = {
            "reason": "zero_baseline",
            "failed_sessions": 0,
            "modes": {
                mode: {
                    "total": sum(
                        total(r) for r in rows if r["mode"] == mode
                    ),
                    "passed": sum(r["passed"] for r in rows if r["mode"] == mode),
                }
                for mode in MODES
            },
        }
        return budget_rules.insufficient(
            len(native), len(native), 0, **diagnostics
        )
    out = {}
    for mode in MODES:
        group = [r for r in rows if r["mode"] == mode]
        ratios = sorted(total(r) / native[r["task"], r["repeat"]] for r in group)
        out[mode] = {
            "total": sum(map(total, group)),
            "reduction": round(100 * (1 - sum(map(total, group)) / base), 1),
            "saved_90": sum(q <= 0.1 for q in ratios),
            "worse": sum(q > 1 for q in ratios),
            "passed": sum(r["passed"] for r in group),
            "format_ok": sum(r["format_ok"] for r in group),
            "mcp_calls": sum(r["mcp_calls"] for r in group),
            "mcp_errors": sum(r["mcp_errors"] for r in group),
        }
    return out


def credentials(home, source=None):
    """Give the private profile the user's provider credentials and no more.

    The new database gets the source's schema, then only the rows of the
    credential and migration tables, copied inside SQLite. Sessions, messages
    and other history never leave the user's file, which is opened read-only,
    and no value passes through this process's memory as Python objects.
    """
    src = source or Path.home() / ".local/share/opencode/opencode.db"
    dest = home / "data" / "opencode"
    dest.mkdir(mode=0o700, parents=True)
    # Owner-only from the first byte.
    os.close(os.open(dest / "opencode.db", os.O_CREAT | os.O_EXCL, 0o600))
    # as_uri escapes characters such as # and ?, which would otherwise cut the
    # path and drop mode=ro.
    target = (dest / "opencode.db").resolve().as_uri()
    with closing(sqlite3.connect(target, uri=True)) as db:
        db.execute("attach database ? as src", (src.resolve().as_uri() + "?mode=ro",))
        objects = db.execute(
            "select type, name, sql from src.sqlite_master "
            "where sql is not null and name not like 'sqlite_%' "
            "order by type != 'table', sql not like 'create virtual%'"
        ).fetchall()
        tables = [name for kind, name, _ in objects if kind == "table"]
        if "credential" not in tables:
            raise SystemExit("OpenCode store has no credential table")
        with db:
            for kind, _, sql in objects:
                if kind in ("table", "index"):
                    try:
                        db.execute(sql)
                    except sqlite3.OperationalError as err:
                        # A virtual table already made its own shadow tables.
                        if "already exists" not in str(err):
                            raise
            for name in tables:
                if name == "credential" or "migration" in name:
                    quoted = '"' + name.replace('"', '""') + '"'
                    db.execute(f"insert into main.{quoted} select * from src.{quoted}")


def exit_cleanly():
    """Let termination unwind, so temporary profiles are removed."""
    for name in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(name, lambda number, _: sys.exit(128 + number))


def study(rows, tasks=sessions.TASKS, repeats=3):
    """Score an all-task run. A failed session counts as a wrong answer.

    Token totals use only the jobs that every profile completed, so one
    profile's failure cannot flatter or penalize another. A study with no
    complete pair or a zero-token baseline is reported as insufficient data.
    """
    if not rows:
        return budget_rules.insufficient(
            0,
            0,
            0,
            failed_sessions=0,
            failure_reasons={},
            profiles={},
            families={},
        )
    check_run(rows, tasks, repeats)
    jobs = budget_rules.job_groups(rows)
    whole = budget_rules.complete_jobs(jobs)
    failed_jobs = len(jobs) - len(whole)
    failed = budget_rules.failed_sessions(rows)
    reasons = budget_rules.failure_reasons(rows)
    detectable = [j for j in whole if total(j["native"]) > 0]

    def score(subset, mode):
        if not subset:
            return {
                "total": None,
                "reduction": None,
                "saved_90": None,
                "cheaper": None,
                "worse": None,
            }
        base = sum(total(j["native"]) for j in subset)
        used = sum(total(j[mode]) for j in subset)
        ratios = [total(j[mode]) / total(j["native"]) for j in subset]
        return {
            "total": used,
            "reduction": round(100 * (1 - used / base), 1) if base else None,
            "saved_90": sum(q <= 0.1 for q in ratios),
            "cheaper": sum(q < 1 for q in ratios),
            "worse": sum(q > 1 for q in ratios),
        }

    profiles = {}
    for mode in MODES:
        group = [j[mode] for j in jobs.values()]
        measured = score(detectable, mode)
        if not detectable:
            measured = {
                "total": None,
                "reduction": None,
                "saved_90": None,
                "cheaper": None,
                "worse": None,
            }
        profiles[mode] = dict(
            measured,
            sessions=len(group),
            passed=sum(bool(r.get("passed")) for r in group),
            format_ok=sum(bool(r.get("format_ok")) for r in group),
            failed=sum(bool(r.get("failure")) for r in group),
        )
    families = {}
    for family in sorted({sessions.FAMILIES[i] for i, _ in jobs}):
        subset = [j for j in detectable if j["native"]["family"] == family]
        group = [j for j in jobs.values() if j["native"]["family"] == family]
        families[family] = {
            mode: dict(
                score(subset, mode),
                passed=sum(bool(j[mode].get("passed")) for j in group),
                sessions=len(group),
            )
            for mode in MODES
        }
    if not detectable:
        return budget_rules.insufficient(
            len(jobs),
            len(whole),
            failed_jobs,
            failed_sessions=failed,
            failure_reasons=reasons,
            zero_baseline_jobs=len(whole),
            profiles=profiles,
            families=families,
        )
    measured_jobs = len(whole) == len(jobs) and len(detectable) == len(jobs)
    out = {
        "status": "complete" if measured_jobs and failed_jobs == 0 else "incomplete",
        "jobs": len(jobs),
        "complete_jobs": len(whole),
        "failed_jobs": failed_jobs,
        "failed_sessions": failed,
        "failure_reasons": reasons,
        "zero_baseline_jobs": len(whole) - len(detectable),
        "eligible_for_release": measured_jobs and failed_jobs == 0,
        "accuracy_comparison": {
            mode: {
                "passed": profiles[mode]["passed"],
                "format_ok": profiles[mode]["format_ok"],
                "sessions": profiles[mode]["sessions"],
            }
            for mode in MODES
        },
        "profiles": profiles,
        "families": families,
    }
    return out


def digest_file(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest() if path else None


def paid(binary, home, model, repeats, budget, tasks=TASKS):
    provenance = {
        "binary_sha256": digest_file(binary),
        "run_id": uuid.uuid4().hex,
        "script": digest_file(__file__),
    }
    env = sessions.isolated_env(home)
    credentials(home)
    catalog = subprocess.check_output(
        ["opencode", "models", "--standalone"], env=env, cwd=home, text=True, timeout=90
    )
    if model not in catalog.splitlines():
        raise SystemExit("model unavailable")
    jobs = plan(model, repeats, tasks)
    # A long run tolerates more stray failures than a short one.
    tolerated = max(2, len(jobs) // 48)
    controller = budget_rules.Budget(
        budget,
        model,
        reserve=RESERVE,
        ceiling=CEILING,
        opt_in=True,
        tolerated_failures=tolerated,
        tolerated_timeouts=tolerated,
    )

    def produce(job):
        _, i, repeat, mode = job
        row = trial(binary, env, model, i, mode, repeat, paid=True)
        row = {**row, **provenance}
        row.setdefault("model", model)
        row.setdefault("task", i)
        row.setdefault("repeat", repeat)
        row.setdefault("mode", mode)
        return row

    budget_rules.enforce(
        controller,
        jobs,
        produce,
        lambda row: print(json.dumps(row), flush=True),
        stopped=lambda state: print(json.dumps(state.stop_summary()), flush=True),
    )
    print(json.dumps({"spent": round(controller.spent, 6)}), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--run", action="store_true")
    parser.add_argument("--paid", metavar="MODEL", help="paid model, e.g. subq/...")
    parser.add_argument("--repeats", type=int, choices=range(1, 6), default=3)
    parser.add_argument("--budget", type=float, default=0.5, help="dollars")
    parser.add_argument("--all-tasks", action="store_true", help="all 24 tasks")
    args = parser.parse_args()
    if args.paid and not 0 < args.budget <= 1:
        parser.error("--budget must be above 0 and at most 1")
    if args.run:
        exit_cleanly()
        with tempfile.TemporaryDirectory(prefix="ts-live-profile-") as profile:
            binary = args.binary.resolve(strict=True)
            if args.paid:
                paid(
                    binary,
                    Path(profile),
                    args.paid,
                    args.repeats,
                    args.budget,
                    sessions.TASKS if args.all_tasks else TASKS,
                )
            else:
                run(binary, Path(profile))
    else:
        tasks = sessions.TASKS if args.all_tasks else TASKS
        print(json.dumps(plan(args.paid, args.repeats, tasks) if args.paid else JOBS))
