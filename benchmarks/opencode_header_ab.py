"""A/B test the preloaded draft's header sentence. Only --run sends prompts.

Arms alternate on build task 6. With --gap the needed fact is in a file the
draft does not hold, so a model that trusts the draft alone must fail.
Paid execution requires --model, --output and --run. --budget is a client-side
guard; it cannot guarantee a provider-side cap during an in-flight request.
"""

import argparse
import json
import tempfile
import uuid
from pathlib import Path

import budget as budget_rules
import opencode_focus as local
import opencode_focus_pilot as pilot
import sessions

ARM_NAMES = ("current", "candidate")
OLD = "Read more if incomplete."
GAP_QUESTION = (
    "Inspect build.log. The first compiler error names a source file and line. "
    "Report the integer assigned on that line of that file. Reply with the integer only."
)


def job(root, n, gap):
    """Return the question and graders for one synthetic project."""
    question, check, exact = sessions.task(root, 6)
    if not gap:
        return question, check, exact
    want = str(4100 + 37 * n)
    (root / "store.go").write_text(
        "package shop\n" + "\n" * 25 + "const retryLimit = " + want + "\n"
    )

    def same(answer):
        return answer.strip() == want

    return GAP_QUESTION, same, same


def rewrite(draft, arm, wording, append=False):
    """Change the candidate arm: replace the header sentence, or append one."""
    if append:
        return draft + "\n" + wording if arm == "candidate" else draft
    if draft.count(OLD) != 1:
        raise ValueError("unexpected draft header")
    return draft.replace(OLD, wording) if arm == "candidate" else draft


def trial(binary, env, model, n, arm, opts):
    row = {"arm": arm, "n": n}
    with tempfile.TemporaryDirectory(prefix="ts-live-") as tmp:
        root = Path(tmp)
        try:
            question, check, exact = job(root, n, opts.gap)
            cfg = local.config(binary, root, env, "focus")
            (root / "opencode.json").write_text(json.dumps(cfg))
            prompt = local.preload(binary, root, env, question)
            data = sessions.run(
                root,
                model,
                rewrite(prompt, arm, opts.wording, opts.append)
                + " Do not modify files or run commands.",
                env=env,
                focus=True,
            )
            usage = sessions.project_usage(binary, root, env)
            tokens = [data.get(key) for key in budget_rules.TOKEN_COUNTS]
            measured = all(
                isinstance(value, int)
                and not isinstance(value, bool)
                and value >= 0
                for value in tokens
            )
            row.update(
                {
                    "calls": usage["calls"],
                    "errors": usage["errors"],
                    "total": sum(tokens) if measured else None,
                    "cost": data.get("reported_cost"),
                    "passed": check(data["answer"]),
                    "format_ok": exact(data["answer"]),
                    "answer": sessions.keep_answer(data["answer"]),
                }
            )
            metered = dict(data)
            metered.setdefault("model", model)
            return row, metered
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
            return row, dict(row, model=model)


def score(rows):
    """Score complete A/B pairs without dividing by an empty baseline."""
    if not rows:
        return budget_rules.insufficient(
            0, 0, 0, failed_sessions=0, failure_reasons={}, arms={}
        )
    pairs = {}
    for row in rows:
        pairs.setdefault(row["n"], {})[row["arm"]] = row
    whole = [
        pair
        for pair in pairs.values()
        if set(ARM_NAMES) <= set(pair)
        and not any(row.get("failure") for row in pair.values())
    ]
    failed_jobs = len(pairs) - len(whole)
    failed = budget_rules.failed_sessions(rows)
    reasons = budget_rules.failure_reasons(rows)
    usable = [
        pair
        for pair in whole
        if isinstance(pair["current"].get("total"), int)
        and not isinstance(pair["current"].get("total"), bool)
        and pair["current"]["total"] > 0
        and isinstance(pair["candidate"].get("total"), int)
        and not isinstance(pair["candidate"].get("total"), bool)
        and pair["candidate"]["total"] >= 0
    ]
    arms = {}
    for arm in ARM_NAMES:
        group = [row for row in rows if row.get("arm") == arm]
        arms[arm] = {
            "total": sum(pair[arm]["total"] for pair in usable) if usable else None,
            "passed": sum(bool(row.get("passed")) for row in group),
            "format_ok": sum(bool(row.get("format_ok")) for row in group),
            "failed": sum(bool(row.get("failure")) for row in group),
            "sessions": len(group),
        }
    if not usable:
        return budget_rules.insufficient(
            len(pairs),
            len(whole),
            failed_jobs,
            failed_sessions=failed,
            failure_reasons=reasons,
            zero_baseline_jobs=len(whole),
            arms=arms,
            current=None,
            candidate=None,
            cheaper=None,
            worse=None,
        )
    current = sum(pair["current"]["total"] for pair in usable)
    candidate = sum(pair["candidate"]["total"] for pair in usable)
    ratios = [pair["candidate"]["total"] / pair["current"]["total"] for pair in usable]
    measured_jobs = len(whole) == len(pairs) and len(usable) == len(pairs)
    return {
        "status": "complete" if measured_jobs and failed_jobs == 0 else "incomplete",
        "jobs": len(pairs),
        "complete_jobs": len(whole),
        "failed_jobs": failed_jobs,
        "failed_sessions": failed,
        "failure_reasons": reasons,
        "zero_baseline_jobs": len(whole) - len(usable),
        "eligible_for_release": measured_jobs and failed_jobs == 0,
        "current": current,
        "candidate": candidate,
        "reduction": round(100 * (1 - candidate / current), 1),
        "cheaper": sum(q < 1 for q in ratios),
        "worse": sum(q > 1 for q in ratios),
        "accuracy_comparison": {
            arm: {"passed": arms[arm]["passed"], "format_ok": arms[arm]["format_ok"]}
            for arm in ARM_NAMES
        },
        "arms": arms,
    }


def run(binary, home, opts, provenance):
    env = sessions.isolated_env(home)
    pilot.credentials(home)
    controller = budget_rules.Budget(
        opts.budget,
        opts.model,
        reserve=pilot.RESERVE,
        ceiling=pilot.CEILING,
        opt_in=True,
        tolerated_failures=1,
        tolerated_timeouts=1,
    )
    rows = []
    jobs = [(n, arm) for n in range(opts.pairs) for arm in ARM_NAMES]

    def persist(reason=None):
        data = dict(provenance, spent=round(controller.spent, 6), rows=rows)
        if reason is not None:
            data["stopped"] = reason
        opts.output.write_text(json.dumps(data, indent=2) + "\n")

    def produce(job):
        n, arm = job
        row, metered = trial(binary, env, opts.model, n, arm, opts)
        rows.append(row)
        return row, metered

    budget_rules.enforce(
        controller,
        jobs,
        produce,
        lambda row: persist(),
        stopped=lambda state: persist(state.reason),
    )


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("--run", action="store_true")
    p.add_argument("--model", required=True)
    p.add_argument("--wording", required=True, help="replacement for: " + OLD)
    p.add_argument("--gap", action="store_true")
    p.add_argument("--append", action="store_true", help="add after the task")
    p.add_argument("--pairs", type=int, choices=range(1, 21), default=10)
    p.add_argument("--budget", type=float, default=0.05, help="dollars")
    p.add_argument("--output", type=Path, required=True)
    opts = p.parse_args()
    if not 0 < opts.budget <= 1:
        p.error("--budget must be above 0 and at most 1")
    binary = opts.binary.resolve(strict=True)
    provenance = {
        "model": opts.model,
        "task": "gap" if opts.gap else 6,
        "old": OLD,
        "append": opts.append,
        "wording": opts.wording,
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
