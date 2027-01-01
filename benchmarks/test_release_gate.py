import unittest
from itertools import product

import compare
import sessions


def session_rows():
    shared = {
        "run_id": "a" * 32,
        "git_commit": "c" * 40,
        "binary_sha256": "b" * 64,
        "benchmark_sha256": sessions.benchmark_sha256(),
        "configuration_sha256": sessions.configuration_sha256(),
        "client_version": "opencode 2.4.6",
        "timestamp": "2026-12-30T12:00:00Z",
    }
    rows = []
    for model, task, repeat, enabled in product(
        sessions.MODELS, sessions.TASKS, range(3), (False, True)
    ):
        fixture, prompt = sessions.expected_provenance(task, enabled)
        if enabled:
            row = {
                "input_including_cache": 2,
                "first_input": 1,
                "input_uncached": 1,
                "output": 0,
                "reasoning": 0,
                "used_mcp": True,
                "mcp_calls": 1,
                "calls": [["tokensaver.read", "completed"]],
            }
        else:
            row = {
                "input_including_cache": 1000,
                "first_input": 100,
                "input_uncached": 900,
                "output": 10,
                "reasoning": 5,
                "used_mcp": False,
                "mcp_calls": 0,
                "calls": [],
            }
        rows.append(
            {
                "model": model,
                "task": task,
                "repeat": repeat,
                "enabled": enabled,
                "family": sessions.FAMILIES[task],
                "steps": 2,
                "seconds": 1,
                "reported_cost": 0,
                "passed": True,
                "format_ok": True,
                "fixture_verified": True,
                "fixture_changes": [],
                "mcp_errors": 0,
                "mcp_failures": {},
                "mcp_repeats": 0,
                "mcp_telemetry_version": 2,
                **shared,
                "fixture_sha256": fixture,
                "prompt_sha256": prompt,
                **row,
            }
        )
    return rows


def offline_rows():
    rows = []
    for encoding in ("o200k_base", "cl100k_base"):
        for family in ("compiler", "tests", "logs", "diff"):
            for i in range(12):
                rows.append(
                    {
                        "encoding": encoding,
                        "split": "development" if i < 4 else "validation",
                        "name": f"{family}-{i:02d}",
                        "original": 5000,
                        "returned": 250,
                        "verified": True,
                    }
                )
    return rows


def changed(rows, match, **fields):
    copy = [dict(row) for row in rows]
    for row in copy:
        if all(row.get(k) == v for k, v in match.items()):
            row.update(fields)
            return copy
    raise AssertionError(f"no row matches {match}")


class ReleaseGateTests(unittest.TestCase):
    def gate(self, sessions_rows=None, offline=None):
        return compare.release_gate(
            offline if offline is not None else offline_rows(),
            sessions_rows if sessions_rows is not None else session_rows(),
        )

    def test_valid_recording_passes_every_requirement(self):
        rows = session_rows()
        report = self.gate(rows)
        self.assertEqual(288, len(rows))
        self.assertEqual(288, report["attempts"])
        self.assertEqual(
            {
                "every_session_completes",
                "valid_metering",
                "verified_provenance",
                "fixture_integrity",
                "nine_of_ten_families",
                "two_of_three_per_task_model",
                "winning_uses_tokensaver",
                "enabled_answers_pass",
                "no_accuracy_regression",
                "no_format_regression",
                "overall_90",
                "both_tokenizers",
            },
            set(report["acceptance"]),
        )
        self.assertTrue(all(report["acceptance"].values()), report["acceptance"])
        self.assertTrue(report["suite_pass"])
        self.assertEqual([], report["rejections"])

    def test_missing_session_fails(self):
        report = self.gate(session_rows()[:-1])
        self.assertFalse(report["complete"])
        self.assertFalse(report["acceptance"]["every_session_completes"])
        self.assertFalse(report["suite_pass"])
        self.assertIn("1 planned trial(s) missing", report["rejections"])

    def test_unmetered_session_fails(self):
        rows = changed(
            session_rows(), {"enabled": False, "task": 0, "repeat": 0}, steps=0
        )
        report = self.gate(rows)
        self.assertFalse(report["acceptance"]["valid_metering"])
        self.assertFalse(report["complete"])
        self.assertFalse(report["suite_pass"])

    def test_unverified_provenance_fails(self):
        rows = session_rows()
        for row in rows:
            row["benchmark_sha256"] = "e" * 64
        report = self.gate(rows)
        self.assertFalse(report["provenance_pass"])
        self.assertFalse(report["acceptance"]["verified_provenance"])
        self.assertFalse(report["suite_pass"])
        with self.assertRaises(ValueError):
            mixed = session_rows()
            mixed[0]["binary_sha256"] = "d" * 64
            compare.compare(mixed)

    def test_nine_of_ten_families_required(self):
        rows = session_rows()
        # Make logs and diff not benefit: enabled output no longer cheaper.
        for i, family in enumerate(sessions.FAMILIES):
            if family in ("logs", "diff"):
                for row in rows:
                    if row["task"] == i and row["enabled"]:
                        row["input_including_cache"] = 1015
                        row["input_uncached"] = 1000
        report = self.gate(rows)
        self.assertFalse(report["coverage_pass"])
        self.assertFalse(report["acceptance"]["nine_of_ten_families"])
        self.assertFalse(report["suite_pass"])
        self.assertIn(
            "workflow coverage below nine of ten families", report["rejections"]
        )

    def test_one_uncovered_family_still_meets_nine_of_ten(self):
        rows = session_rows()
        for i, family in enumerate(sessions.FAMILIES):
            if family == "logs":
                for row in rows:
                    if row["task"] == i and row["enabled"]:
                        row["input_including_cache"] = 1015
                        row["input_uncached"] = 1000
        report = self.gate(rows)
        self.assertTrue(report["coverage_pass"])
        self.assertTrue(report["acceptance"]["nine_of_ten_families"])
        self.assertTrue(report["acceptance"]["two_of_three_per_task_model"])
        self.assertTrue(report["suite_pass"], report["rejections"])

    def test_coverage_needs_two_of_three_repeats_on_each_model(self):
        rows = session_rows()
        target = next(row for row in rows if row["enabled"] and row["task"] == 4)
        model = target["model"]
        for row in rows:
            if (
                row["task"] == 4
                and row["model"] == model
                and row["enabled"]
                and row["repeat"] in (0, 1)
            ):
                row["input_including_cache"] = 1015
                row["input_uncached"] = 1000
        report = self.gate(rows)
        family = sessions.FAMILIES[4]
        self.assertFalse(report["workflows"][family]["covered"])
        self.assertFalse(report["acceptance"]["two_of_three_per_task_model"])
        self.assertFalse(report["suite_pass"])

    def test_winning_session_must_use_tokensaver(self):
        rows = session_rows()
        for row in rows:
            if row["enabled"] and row["task"] == 0 and row["repeat"] == 0 and row["model"] == sessions.MODELS[0]:
                row["used_mcp"] = False
                row["mcp_calls"] = 0
                row["calls"] = []
        report = self.gate(rows)
        self.assertEqual(1, report["wins_without_usage"])
        self.assertFalse(report["acceptance"]["winning_uses_tokensaver"])
        self.assertFalse(report["suite_pass"])

    def test_enabled_answer_must_pass(self):
        rows = changed(
            session_rows(),
            {"enabled": True, "task": 0, "repeat": 0, "model": sessions.MODELS[0]},
            passed=False,
        )
        report = self.gate(rows)
        self.assertFalse(report["acceptance"]["enabled_answers_pass"])
        self.assertFalse(report["quality_pass"])
        self.assertTrue(report["regressions"])
        self.assertFalse(report["suite_pass"])

    def test_format_regression_fails(self):
        rows = changed(
            session_rows(),
            {"enabled": True, "task": 0, "repeat": 0, "model": sessions.MODELS[0]},
            format_ok=False,
        )
        report = self.gate(rows)
        self.assertTrue(report["format_regressions"])
        self.assertFalse(report["acceptance"]["no_format_regression"])
        self.assertFalse(report["quality_pass"])
        self.assertFalse(report["suite_pass"])

    def test_overall_savings_must_reach_90_percent(self):
        rows = session_rows()
        for row in rows:
            if row["enabled"]:
                row["input_including_cache"] = 120
                row["input_uncached"] = 100
                row["first_input"] = 10
        report = self.gate(rows)
        self.assertTrue(report["quality_pass"])
        self.assertTrue(report["coverage_pass"])
        self.assertFalse(report["overall_pass"])
        self.assertFalse(report["acceptance"]["overall_90"])
        self.assertFalse(report["suite_pass"])

    def test_both_tokenizers_must_pass_offline(self):
        offline = offline_rows()
        for row in offline:
            if row["encoding"] == "cl100k_base" and row["split"] == "validation":
                row["returned"] = 1000
        report = self.gate(offline=offline)
        self.assertFalse(report["output_pass"])
        self.assertFalse(report["acceptance"]["both_tokenizers"])
        self.assertFalse(report["suite_pass"])

    def test_fixture_integrity_must_be_explicitly_verified(self):
        rows = session_rows()
        for row in rows:
            row.pop("fixture_verified")
        report = self.gate(rows)
        self.assertFalse(report["acceptance"]["fixture_integrity"])
        self.assertFalse(report["suite_pass"])
        self.assertIn(
            "fixture integrity was not verified for every trial",
            report["rejections"],
        )
        rows = changed(
            session_rows(),
            {"enabled": False, "task": 0, "repeat": 0},
            fixture_verified=False,
        )
        report = self.gate(rows)
        self.assertFalse(report["acceptance"]["fixture_integrity"])
        self.assertFalse(report["suite_pass"])

    def test_experimental_arms_are_not_release_rows(self):
        rows = session_rows()
        rows[0]["mode"] = "preload"
        with self.assertRaises(ValueError):
            compare.compare(rows)

    def test_gate_rejects_a_missing_offline_row(self):
        offline = offline_rows()[:-1]
        report = self.gate(offline=offline)
        self.assertFalse(report["output_pass"])
        self.assertFalse(report["suite_pass"])


if __name__ == "__main__":
    unittest.main()
