"""Evaluate a complete paired trial before considering a public claim."""

import argparse
import json
import math
from collections import Counter
from itertools import product
from pathlib import Path
from statistics import median

import provenance
import telemetry
from sessions import (
    FAMILIES,
    MODELS,
    TASKS,
    benchmark_sha256,
    configuration_sha256,
    expected_provenance,
)

KEY = ("model", "task", "repeat", "enabled")
METRICS = (
    "input_including_cache",
    "first_input",
    "input_uncached",
    "output",
    "reasoning",
    "steps",
    "reported_cost",
    "seconds",
)


def offline_pass(rows):
    encodings = ("o200k_base", "cl100k_base")
    expected = {
        (encoding, "development" if i < 4 else "validation", f"{family}-{i:02}")
        for encoding in encodings
        for family in ("compiler", "tests", "logs", "diff")
        for i in range(12)
    }
    for row in rows:
        key = (row.get("encoding"), row.get("split"), row.get("name"))
        if (
            key not in expected
            or row.get("verified") is not True
            or any(
                type(row.get(k)) is not int or row[k] <= 0
                for k in ("original", "returned")
            )
            or key[0] == "o200k_base"
            and row["original"] < 4000
        ):
            return False
        expected.remove(key)
    if expected:
        return False
    for encoding in encodings:
        group = [
            r for r in rows if r["encoding"] == encoding and r["split"] == "validation"
        ]
        original = sum(r["original"] for r in group)
        returned = sum(r["returned"] for r in group)
        ratios = [r["returned"] / r["original"] for r in group]
        if (
            returned * 10 > original
            or median(ratios) > 0.1
            or sum(q <= 0.1 for q in ratios) < 26
        ):
            return False
    return True


def total(r):
    return r["input_including_cache"] + r["output"] + r["reasoning"]


def numeric_metric(r, key):
    value = r.get(key)
    if type(value) in (int, float) and math.isfinite(value):
        return value
    return 0


def recorded_calls(r):
    calls = r.get("calls")
    return calls if isinstance(calls, list) else []


def failed_calls(r):
    return sum(
        isinstance(call, (list, tuple))
        and len(call) == 2
        and call[1] != "completed"
        for call in recorded_calls(r)
    )


def fixture_clean(row):
    """True only when every integrity field agrees the fixture was untouched."""
    return (
        row.get("fixture_verified") is True
        and row.get("fixture_changes") == []
        and row.get("fixture_modified", False) is False
        and row.get("failure") not in ("fixture_modified", "fixture_unverified")
    )


def metered(r, *, modern=False):
    if not (
        all(type(r.get(k)) is int and r[k] >= 0 for k in METRICS[:-2])
        and r["input_including_cache"] >= r["input_uncached"]
        and 0 < r["first_input"] <= r["input_including_cache"]
        and r["steps"] > 0
        and all(
            type(r.get(k)) is int and r[k] >= 0 for k in ("mcp_calls", "mcp_errors")
        )
        and r["mcp_errors"] <= r["mcp_calls"]
        and r.get("used_mcp") == (r["mcp_calls"] > r["mcp_errors"])
        and all(type(r.get(k)) is bool for k in ("used_mcp", "format_ok", "passed"))
        and type(r.get("seconds")) in (float, int)
        and math.isfinite(r["seconds"])
        and r["seconds"] >= 0
        and type(r.get("reported_cost")) in (float, int)
        and r["reported_cost"] == 0
    ):
        return False
    if not modern:
        return True
    # A modern row qualifies only under telemetry contract version 2 with its
    # all-repeat count, so missing data disqualifies it. The outcome split may
    # be absent (unknown), since no release figure reads it; a recorded value
    # must still satisfy every invariant.
    version = r.get("mcp_telemetry_version")
    if not (
        type(version) is int
        and version == telemetry.VERSION
        and "mcp_repeats" in r
        and telemetry.validate(r)
        and all(isinstance(k, str) and k for k in r["mcp_failures"])
    ):
        return False
    calls = r.get("calls")
    return isinstance(calls, list) and all(
        isinstance(call, (list, tuple))
        and len(call) == 2
        and isinstance(call[0], str)
        and call[0]
        and isinstance(call[1], str)
        and call[1]
        for call in calls
    )


def contaminated_baseline(r):
    if r.get("enabled") is not False:
        return False
    if r.get("mcp_calls") not in (0, None):
        return True
    if r.get("mcp_errors") not in (0, None):
        return True
    if r.get("used_mcp") not in (False, None):
        return True
    if r.get("mcp_failures"):
        return True
    if any(
        r.get(key) not in (0, None)
        for key in (
            "mcp_repeats",
            "mcp_repeat_failures",
            "mcp_repeated_successes",
            "mcp_followup_successes",
        )
    ):
        return True
    return any(
        isinstance(call, (list, tuple))
        and call
        and "tokensaver" in str(call[0]).lower()
        for call in (r.get("calls") or [])
    )


def evaluate_workflows(index, *, usage_key="used_mcp"):
    """A category needs a majority of useful pairs for every task and model."""
    families = {}
    for family in sorted(set(FAMILIES)):
        tasks = [i for i in TASKS if FAMILIES[i] == family]
        covered = True
        before = after = wins = 0
        for model, i in product(MODELS, tasks):
            useful = 0
            for repeat in range(3):
                base, enabled = [
                    index[model, i, repeat, flag] for flag in (False, True)
                ]
                before += total(base)
                after += total(enabled)
                if (
                    enabled[usage_key]
                    and enabled["passed"]
                    and base["passed"]
                    and total(enabled) < total(base)
                ):
                    useful += 1
            wins += useful
            covered = covered and useful >= 2
        families[family] = {
            "pairs": len(tasks) * 3 * len(MODELS),
            "useful_pairs": wins,
            "covered": covered,
            "baseline_tokens": before,
            "enabled_tokens": after,
            "reduction": 1 - after / before,
        }
    return families


def compare(rows):
    for index, r in enumerate(rows):
        if type(r.get("enabled")) is not bool:
            raise ValueError(f"row {index}: enabled must be a boolean")
        if type(r.get("task")) is not int or r["task"] not in TASKS:
            raise ValueError(f"row {index}: invalid task")
        if type(r.get("repeat")) is not int or r["repeat"] not in range(3):
            raise ValueError(f"row {index}: invalid repeat")
        if r.get("family") != FAMILIES[r["task"]]:
            raise ValueError(f"row {index}: task family does not match task")
        if r.get("mode", "standard") != "standard":
            raise ValueError(f"row {index}: unexpected mode")
        if not isinstance(r.get("model"), str) or not r["model"]:
            raise ValueError(f"row {index}: missing model")
    fmt = provenance.collection_format(rows)
    identity = provenance.validate_modern(rows) if fmt == "modern" else {}
    expected = set(product(MODELS, TASKS, range(3), (False, True)))
    index = {tuple(r[k] for k in KEY): r for r in rows}
    if len(index) != len(rows):
        raise ValueError("duplicate trial rows")
    if not set(index) <= expected:
        raise ValueError("unexpected trial identity")
    provenance_errors = []
    if fmt == "legacy":
        provenance_errors.append("legacy recording lacks benchmark provenance")
    else:
        current_benchmark = benchmark_sha256()
        current_configuration = configuration_sha256()
        for r in rows:
            expected_fixture, expected_prompt = expected_provenance(
                r["task"], r["enabled"]
            )
            if r["fixture_sha256"] != expected_fixture:
                message = (
                    f"fixture digest does not match benchmark fixture for task {r['task']}"
                )
                if message not in provenance_errors:
                    provenance_errors.append(message)
            if r["prompt_sha256"] != expected_prompt:
                arm = "enabled" if r["enabled"] else "baseline"
                message = (
                    f"prompt digest does not match benchmark prompt for task "
                    f"{r['task']} ({arm})"
                )
                if message not in provenance_errors:
                    provenance_errors.append(message)
        if any(r["benchmark_sha256"] != current_benchmark for r in rows):
            provenance_errors.append(
                "benchmark_sha256 does not match the current benchmark implementation"
            )
        if any(r["configuration_sha256"] != current_configuration for r in rows):
            provenance_errors.append(
                "configuration_sha256 does not match the current benchmark configuration"
            )
        if {r["model"] for r in rows} != set(MODELS):
            provenance_errors.append(
                "recorded model set does not match the expected model set"
            )
    provenance_pass = fmt == "modern" and not provenance_errors
    report = {
        "attempts": len(rows),
        "missing": len(expected - index.keys()),
        "errors": dict(Counter(r["failure"] for r in rows if "failure" in r)),
        "provenance": {
            "format": fmt,
            "pass": provenance_pass,
            "errors": provenance_errors,
            **identity,
        },
        "provenance_pass": provenance_pass,
        "groups": [],
        "regressions": [],
        "format_regressions": [],
        "coverage_pass": False,
        "overall_pass": False,
    }
    for model, enabled in product(MODELS, (False, True)):
        group = [r for r in rows if r["model"] == model and r["enabled"] == enabled]
        totals = {
            key: round(sum(numeric_metric(r, key) for r in group), 3)
            for key in METRICS
        }
        report["groups"].append(
            dict(
                model=model,
                enabled=enabled,
                attempts=len(group),
                passed=sum(bool(r.get("passed")) for r in group),
                format_ok=sum(bool(r.get("format_ok")) for r in group),
                used_mcp=sum(bool(r.get("used_mcp")) for r in group),
                mcp_calls=sum(numeric_metric(r, "mcp_calls") for r in group),
                mcp_errors=sum(numeric_metric(r, "mcp_errors") for r in group),
                calls=sum(len(recorded_calls(r)) for r in group),
                failed_calls=sum(failed_calls(r) for r in group),
                metered=sum(metered(r) for r in group),
                **totals,
            )
        )
    modern = fmt == "modern"
    report["complete"] = (
        not report["missing"]
        and not report["errors"]
        and all(metered(r, modern=modern) for r in rows)
    )
    if report["complete"]:
        for m, i, repeat in product(MODELS, TASKS, range(3)):
            base, enabled = [index[m, i, repeat, flag] for flag in (False, True)]
            if base["passed"] and not enabled["passed"]:
                report["regressions"].append([m, i, repeat])
            if base["format_ok"] and not enabled["format_ok"]:
                report["format_regressions"].append([m, i, repeat])
        baseline, enabled = [
            sum(r["input_including_cache"] for r in rows if r["enabled"] == flag)
            for flag in (False, True)
        ]
        report["session_input_reduction"] = 1 - enabled / baseline if baseline else None
        families = evaluate_workflows(index)
        report["workflows"] = families
        count = sum(f["covered"] for f in families.values())
        report["workflow_coverage"] = count / len(families)
        report["coverage_pass"] = 10 * count >= 9 * len(families)
        before = sum(f["baseline_tokens"] for f in families.values())
        after = sum(f["enabled_tokens"] for f in families.values())
        report["baseline_tokens"] = before
        report["enabled_tokens"] = after
        report["overall_reduction"] = 1 - after / before
        report["overall_pass"] = 10 * after <= before
        floor = sum(r["first_input"] for r in rows if r["enabled"])
        report["first_input_floor"] = floor
        report["maximum_reduction_with_same_first_inputs"] = 1 - floor / before
    complete = report["complete"]
    enabled_rows = [r for r in rows if r["enabled"]]
    wins_without_usage = 0
    if complete:
        for m, i, repeat in product(MODELS, TASKS, range(3)):
            base, enabled = [
                index[m, i, repeat, flag] for flag in (False, True)
            ]
            if (
                base["passed"]
                and enabled["passed"]
                and total(enabled) < total(base)
                and not enabled["used_mcp"]
            ):
                wins_without_usage += 1
    report["wins_without_usage"] = wins_without_usage
    fixture_ok = bool(rows) and all(fixture_clean(r) for r in rows)
    report["fixture_integrity"] = fixture_ok
    families_cov = report.get("workflows", {})
    two_of_three = complete and all(
        f["covered"] for f in families_cov.values() if f["useful_pairs"] > 0
    )
    report["acceptance"] = {
        "every_session_completes": complete,
        "valid_metering": bool(rows)
        and all(metered(r, modern=modern) for r in rows),
        "verified_provenance": provenance_pass,
        "fixture_integrity": complete and fixture_ok,
        "nine_of_ten_families": report.get("coverage_pass", False),
        "two_of_three_per_task_model": two_of_three,
        "winning_uses_tokensaver": complete and wins_without_usage == 0,
        "enabled_answers_pass": complete
        and all(r["passed"] for r in enabled_rows),
        "no_accuracy_regression": complete and not report.get("regressions", []),
        "no_format_regression": complete
        and not report.get("format_regressions", []),
        "overall_90": report.get("overall_pass", False),
    }
    report["quality_pass"] = (
        report["complete"]
        and not report["regressions"]
        and not report["format_regressions"]
        and all(r["passed"] for r in rows if r["enabled"])
        and not any(contaminated_baseline(r) for r in rows)
        and (not modern or fixture_ok)
    )
    rejections = list(provenance_errors)
    if report["missing"]:
        rejections.append(f"{report['missing']} planned trial(s) missing")
    if report["errors"]:
        details = ", ".join(
            f"{key}={value}"
            for key, value in sorted(
                report["errors"].items(), key=lambda item: str(item[0])
            )
        )
        rejections.append(f"failed model responses: {details}")
    unmetered_count = sum(not metered(r, modern=modern) for r in rows)
    if unmetered_count:
        rejections.append(
            f"{unmetered_count} trial(s) have invalid or incomplete usage records"
        )
    if report["complete"]:
        if report["regressions"]:
            rejections.append(f"{len(report['regressions'])} paired regression(s)")
        if report["format_regressions"]:
            rejections.append(
                f"{len(report['format_regressions'])} format regression(s)"
            )
        if not all(r["passed"] for r in rows if r["enabled"]):
            rejections.append("at least one enabled answer failed")
        if not report["coverage_pass"]:
            rejections.append("workflow coverage below nine of ten families")
        if not report["overall_pass"]:
            rejections.append("overall token reduction below 90%")
        if wins_without_usage:
            rejections.append(
                f"{wins_without_usage} cheaper correct session(s) without TokenSaver use"
            )
        if not fixture_ok:
            rejections.append(
                "fixture integrity was not verified for every trial"
            )
    if any(contaminated_baseline(r) for r in rows):
        rejections.append("native baseline contains TokenSaver usage")
    report["rejections"] = rejections
    return report


def release_gate(offline_rows, session_rows):
    """Evaluate every release requirement and keep it separate from studies."""
    report = compare(session_rows)
    report["output_pass"] = offline_pass(offline_rows)
    report["acceptance"]["both_tokenizers"] = report["output_pass"]
    report["suite_pass"] = all(report["acceptance"].values())
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("offline", type=Path, help="measure.py --format json")
    parser.add_argument("sessions", type=Path, help="sessions.py --run JSONL")
    args = parser.parse_args()
    report = release_gate(
        json.loads(args.offline.read_text()),
        [json.loads(line) for line in args.sessions.read_text().splitlines()],
    )
    print(json.dumps(report, indent=2))
    if not report["suite_pass"]:
        raise SystemExit("Insufficient evidence for a headline claim")


if __name__ == "__main__":
    main()
