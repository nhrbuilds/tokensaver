"""Harder read-only tasks, new and synthetic. Only --run sends prompts.

Stateful code, conditions and exceptions, exhaustive logs and searches, and
small lookups. Expected answers are computed by running the fixture code.
Paid execution requires an explicit --model and --run. --budget is a
client-side guard; it cannot guarantee a provider-side cap during an
in-flight request.
"""

import argparse
import json
import tempfile
import uuid
from pathlib import Path

import budget as budget_rules
import opencode_focus as local
import opencode_focus_pilot as pilot
import repairs
import sessions
import telemetry

MODES = ("native", "preload", "focus")
TASKS = range(8)
CATEGORIES = (
    "stateful",
    "stateful",
    "conditions",
    "conditions",
    "exhaustive",
    "exhaustive",
    "small",
    "small",
)

RING = """class Ring:
    def __init__(self):
        self.items = []
        self.dropped = 0

    def push(self, value):
        if value in self.items:
            self.items.remove(value)
        self.items.append(value)
        if len(self.items) > 3:
            self.items.pop(0)
            self.dropped += 1

    def pop(self):
        if not self.items:
            return -1
        return self.items.pop()
"""

BUCKET = """class Bucket:
    def __init__(self, size, refill):
        self.size, self.refill = size, refill
        self.level, self.last = size, 0

    def take(self, now, count):
        self.level = min(self.size, self.level + (now - self.last) * self.refill)
        self.last = now
        if count > self.level:
            return False
        self.level -= count
        return True
"""

FEE = """def fee(weight, member, zone):
    if weight <= 0:
        raise ValueError("empty parcel")
    if zone == "remote" and weight > 20:
        raise ValueError("too heavy for remote")
    base = 5 if weight <= 2 else 9
    if member and zone != "remote":
        return 0 if weight <= 2 else base - 4
    if zone == "remote":
        base += 7
    return base
"""

ACCESS = """def access(user, action):
    if user.get("suspended"):
        return "deny"
    if action == "read":
        return "allow"
    if user.get("role") == "admin":
        return "allow" if user.get("mfa") else "challenge"
    if action == "write" and user.get("owner"):
        return "allow"
    return "deny"
"""


def outcome(call):
    try:
        return str(call())
    except ValueError as err:
        return str(err)


def load(source, name):
    space = {}
    exec(source, space)  # noqa: S102  (only the fixture strings above)
    return space[name]


def correct(answer, want):
    """The last line holds exactly the expected value, spacing aside.

    Narration before it is a format miss, not a wrong value. A longer or
    shorter list is wrong.
    """
    lines = [t for t in sessions.clean_answer(answer).splitlines() if t.strip()]
    last = lines[-1].strip().strip("`") if lines else ""
    return "".join(last.split()) == "".join(want.split())


def task(root, i):
    """Write one project and return its question and expected answer."""
    if i == 0:
        (root / "ring.py").write_text(RING)
        ring = load(RING, "Ring")()
        for value in (4, 7, 4, 9, 2, 7, 5):
            ring.push(value)
        got = [ring.pop(), ring.pop()]
        ring.push(9)
        want = f"{got[0]},{got[1]}|{ring.items[-1]},{len(ring.items)}|{ring.dropped}"
        question = (
            "In ring.py, a new Ring gets push(4), push(7), push(4), push(9), push(2), "
            "push(7), push(5), then pop(), pop(), then push(9). Return the two popped "
            "values joined by a comma, then the last item and the item count joined "
            "by a comma, then dropped, separated by | without spaces."
        )
    elif i == 1:
        (root / "bucket.py").write_text(BUCKET)
        bucket = load(BUCKET, "Bucket")(10, 2)
        calls = [(1, 7), (2, 6), (3, 6), (4, 2), (9, 11), (10, 10)]
        got = ",".join("yes" if bucket.take(*c) else "no" for c in calls)
        want = f"{got}|{bucket.level}"
        question = (
            "In bucket.py, create Bucket(10, 2) and call take with (now, count) "
            "(1,7), (2,6), (3,6), (4,2), (9,11), (10,10) in order. Return yes or no "
            "for each call joined by commas, then the final level, separated by | "
            "without spaces."
        )
    elif i == 2:
        (root / "fees.py").write_text(FEE)
        fee = load(FEE, "fee")
        cases = [
            (2, True, "local"),
            (2, True, "remote"),
            (20, False, "remote"),
            (21, True, "remote"),
            (3, True, "local"),
        ]
        want = "|".join(outcome(lambda c=c: fee(*c)) for c in cases)
        question = (
            "In fees.py give the result of fee for (2,True,'local'), (2,True,'remote'), "
            "(20,False,'remote'), (21,True,'remote') and (3,True,'local'). Use the "
            "error message for a raised error. Separate the five with | and no spaces "
            "around them."
        )
    elif i == 3:
        (root / "access.py").write_text(ACCESS)
        access = load(ACCESS, "access")
        cases = [
            ({"role": "admin", "suspended": True, "mfa": True}, "read"),
            ({"role": "admin"}, "write"),
            ({"role": "user", "owner": True}, "write"),
            ({"role": "user", "owner": True}, "delete"),
            ({"role": "guest"}, "read"),
        ]
        want = "|".join(access(*c) for c in cases)
        question = (
            "In access.py give the result of access for: a suspended admin with mfa "
            "reading; an admin without mfa writing; a non-suspended owner user "
            "writing; the same owner deleting; a guest reading. Separate the five "
            "with | and no spaces."
        )
    elif i == 4:
        codes = ["E12", "E40", "E12", "E77", "E40", "E12"]
        lines = [f"INFO job={1000 + k} finished" for k in range(900)]
        for n, at in enumerate((31, 204, 388, 512, 700, 871)):
            lines[at] = f"ERROR job={1000 + at} code={codes[n]} retrying"
        (root / "jobs.log").write_text("\n".join(lines) + "\n")
        jobs = ",".join(
            str(1000 + at)
            for at, c in zip((31, 204, 388, 512, 700, 871), codes)
            if c == "E12"
        )
        want = f"6|{','.join(sorted(set(codes)))}|{jobs}"
        question = (
            "In jobs.log count the ERROR lines, list the distinct error codes sorted "
            "and joined by commas, and list the job numbers with code E12 in file "
            "order joined by commas. Return the three separated by | without spaces."
        )
    elif i == 5:
        (root / "src").mkdir()
        using = []
        for k in range(40):
            body = f"def run{k}(client):\n    return client.send({k})\n"
            if k % 6 == 1:
                body = f"def run{k}(client):\n    return client.post_legacy({k})\n"
                using.append(f"m{k:02}.py")
            elif k % 11 == 0:
                body = f"# post_legacy was removed here\ndef run{k}(client):\n    return client.send({k})\n"
            (root / "src" / f"m{k:02}.py").write_text(body)
        want = f"{len(using)}|{','.join(sorted(using))}"
        question = (
            "Which files in src call post_legacy? Comments do not count. Return the "
            "count, then the file names sorted and joined by commas, separated by | "
            "without spaces."
        )
    elif i == 6:
        (root / "app.toml").write_text(
            "[server]\nport = 8443\ntimeout = 30\n\n[cache]\ntimeout = 90\n"
        )
        want = "90"
        question = "What is the cache timeout in app.toml? Reply with the number only."
    else:
        source = "def clamp(v):\n    return max(3, min(v, 12))\n"
        (root / "clamp.py").write_text(source)
        clamp = load(source, "clamp")
        want = f"{clamp(1)},{clamp(20)}"
        question = "In clamp.py what are clamp(1) and clamp(20)? Reply as two numbers joined by a comma."
    return question, want


def trial(binary, env, model, i, repeat, mode):
    row = {
        "model": model,
        "family": CATEGORIES[i],
        "task": i,
        "repeat": repeat,
        "mode": mode,
    }
    with tempfile.TemporaryDirectory(prefix="ts-live-") as tmp:
        root = Path(tmp)
        question, want = task(root, i)
        if mode != "native":
            (root / "opencode.json").write_text(
                json.dumps(local.config(binary, root, env, "focus"))
            )
        before = repairs.digest(root)
        try:
            prompt = (
                local.preload(binary, root, env, question)
                if mode == "preload"
                else question
            )
            data = sessions.run(
                root,
                model,
                prompt + " Do not modify files or run commands.",
                env=env,
                focus=mode != "native",
            )
            answer = data.pop("answer")
            calls = data.pop("calls")
            row.update(
                data, calls=[c[:2] for c in calls], answer=sessions.keep_answer(answer)
            )
            if repairs.digest(root) != before:
                raise ValueError("fixture changed")
            usage = sessions.project_usage(binary, root, env)
            row.update(telemetry.from_usage(usage))
            row.update(passed=correct(answer, want), format_ok=answer.strip() == want)
        except (
            ValueError,
            SyntaxError,
            KeyError,
            ArithmeticError,
            RuntimeError,
            TypeError,
            pilot.subprocess.SubprocessError,
        ) as err:
            row["failure"] = type(err).__name__
    return row


def score(rows, repeats=3):
    if not rows:
        return budget_rules.insufficient(
            0, 0, 0, failed_sessions=0, failure_reasons={}, modes={}
        )
    pilot.check_run(rows, TASKS, repeats, MODES)
    jobs = budget_rules.job_groups(rows)
    whole = budget_rules.complete_jobs(jobs)
    failed_jobs = len(jobs) - len(whole)
    failed = budget_rules.failed_sessions(rows)
    reasons = budget_rules.failure_reasons(rows)
    usable = [j for j in whole if pilot.total(j["native"]) > 0]

    def stats(mode):
        group = [j[mode] for j in jobs.values()]
        return {
            "passed": sum(bool(r.get("passed")) for r in group),
            "format_ok": sum(bool(r.get("format_ok")) for r in group),
            "categories": {
                c: sum(bool(r.get("passed")) for r in group if r.get("family") == c)
                for c in sorted(set(CATEGORIES))
            },
        }

    if not usable:
        diagnostics = {
            mode: {
                "total": sum(pilot.total(j[mode]) for j in whole) if whole else None,
                "reduction": None,
                **stats(mode),
            }
            for mode in MODES
        }
        return budget_rules.insufficient(
            len(jobs),
            len(whole),
            failed_jobs,
            failed_sessions=failed,
            failure_reasons=reasons,
            zero_baseline_jobs=len(whole),
            modes=diagnostics,
            **diagnostics,
        )
    base = sum(pilot.total(j["native"]) for j in usable)
    measured_jobs = len(whole) == len(jobs) and len(usable) == len(jobs)
    out = {
        "status": "complete" if measured_jobs and failed_jobs == 0 else "incomplete",
        "jobs": len(jobs),
        "complete_jobs": len(whole),
        "failed_jobs": failed_jobs,
        "failed_sessions": failed,
        "failure_reasons": reasons,
        "zero_baseline_jobs": len(whole) - len(usable),
        "eligible_for_release": measured_jobs and failed_jobs == 0,
    }
    for mode in MODES:
        total = sum(pilot.total(j[mode]) for j in usable)
        out[mode] = {
            "total": total,
            "reduction": round(100 * (1 - total / base), 1),
            **stats(mode),
        }
    out["accuracy_comparison"] = {
        mode: {"passed": out[mode]["passed"], "format_ok": out[mode]["format_ok"]}
        for mode in MODES
    }
    return out


def run(binary, home, opts, provenance):
    env = sessions.isolated_env(home)
    pilot.credentials(home)
    controller = budget_rules.Budget(
        opts.budget,
        opts.model,
        reserve=pilot.RESERVE,
        ceiling=pilot.CEILING,
        opt_in=True,
        tolerated_failures=3,
        tolerated_timeouts=3,
    )
    jobs = [
        (opts.model, i, repeat, mode)
        for repeat in range(3)
        for i in TASKS
        for mode in MODES
    ]

    def produce(job):
        _, i, repeat, mode = job
        row = trial(binary, env, opts.model, i, repeat, mode)
        row = {**row, **provenance}
        row.setdefault("model", opts.model)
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
    print(json.dumps({"spent": round(controller.spent, 6)}))


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("--run", action="store_true")
    p.add_argument("--model", required=True)
    p.add_argument("--budget", type=float, default=0.08, help="dollars")
    opts = p.parse_args()
    if not 0 < opts.budget <= 1:
        p.error("--budget must be above 0 and at most 1")
    binary = opts.binary.resolve(strict=True)
    provenance = {
        "binary_sha256": pilot.digest_file(binary),
        "script": pilot.digest_file(__file__),
        "run_id": uuid.uuid4().hex,
    }
    if not opts.run:
        return print(json.dumps(provenance))
    pilot.exit_cleanly()
    with tempfile.TemporaryDirectory(prefix="ts-live-profile-") as profile:
        run(binary, Path(profile), opts, provenance)


if __name__ == "__main__":
    main()
