import unittest
from itertools import product
from pathlib import Path
from unittest.mock import patch

import compare
import provenance
import sessions


def modern_rows():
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
    for key in product(sessions.MODELS, sessions.TASKS, range(3), (False, True)):
        model, task, repeat, enabled = key
        fixture, prompt = sessions.expected_provenance(task, enabled)
        rows.append(
            {
                "model": model,
                "task": task,
                "repeat": repeat,
                "enabled": enabled,
                "family": sessions.FAMILIES[task],
                "input_including_cache": 1,
                "first_input": 1,
                "input_uncached": 1,
                "output": 1,
                "reasoning": 1,
                "steps": 1,
                "seconds": 1,
                "reported_cost": 0,
                "passed": True,
                "format_ok": True,
                "fixture_verified": True,
                "fixture_changes": [],
                "used_mcp": enabled,
                "mcp_calls": int(enabled),
                "mcp_errors": 0,
                "mcp_failures": {},
                "mcp_repeats": 0,
                "mcp_telemetry_version": 2,
                "calls": [],
                **shared,
                "fixture_sha256": fixture,
                "prompt_sha256": prompt,
            }
        )
    return rows


def changed(rows, index=0, **fields):
    copy = [dict(row) for row in rows]
    copy[index].update(fields)
    return copy


class BenchmarkProvenanceTests(unittest.TestCase):
    def test_valid_modern_recording_passes(self):
        rows = modern_rows()
        report = compare.compare(rows)
        self.assertEqual("modern", report["provenance"]["format"])
        self.assertEqual([], report["provenance"]["errors"])
        self.assertTrue(report["provenance_pass"])
        self.assertTrue(report["complete"])
        self.assertTrue(report["quality_pass"])
        # The protocol gives only the enabled arm different instructions.
        self.assertEqual(rows[0]["fixture_sha256"], rows[1]["fixture_sha256"])
        self.assertNotEqual(rows[0]["prompt_sha256"], rows[1]["prompt_sha256"])

    def test_two_run_ids_rejected(self):
        rows = changed(modern_rows(), run_id="2" * 32)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("run_id", str(caught.exception))

    def test_two_binary_hashes_rejected(self):
        rows = changed(modern_rows(), binary_sha256="9" * 64)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("binary_sha256", str(caught.exception))

    def test_two_benchmark_revisions_rejected(self):
        rows = changed(modern_rows(), benchmark_sha256="9" * 64)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("benchmark_sha256", str(caught.exception))

    def test_two_client_versions_rejected(self):
        rows = changed(modern_rows(), client_version="opencode 2.4.7")
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("client_version", str(caught.exception))

    def test_two_git_commits_rejected(self):
        rows = changed(modern_rows(), git_commit="9" * 40)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("git_commit", str(caught.exception))

    def test_two_configuration_hashes_rejected(self):
        rows = changed(modern_rows(), configuration_sha256="9" * 64)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("configuration_sha256", str(caught.exception))

    def test_altered_fixtures_rejected(self):
        rows = changed(modern_rows(), fixture_sha256="9" * 64)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("fixture", str(caught.exception))
        rows = modern_rows()
        for row in rows:
            if row["task"] == 0:
                row["fixture_sha256"] = "9" * 64
        report = compare.compare(rows)
        self.assertFalse(report["provenance_pass"])
        self.assertTrue(
            any("fixture digest" in error for error in report["provenance"]["errors"])
        )

    def test_mismatched_task_prompts_rejected(self):
        rows = changed(modern_rows(), prompt_sha256="9" * 64)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("prompt", str(caught.exception))
        rows = modern_rows()
        for row in rows:
            if row["task"] == 0 and not row["enabled"]:
                row["prompt_sha256"] = "9" * 64
        report = compare.compare(rows)
        self.assertFalse(report["provenance_pass"])
        self.assertTrue(
            any("prompt digest" in error for error in report["provenance"]["errors"])
        )

    def test_duplicate_results_rejected(self):
        rows = modern_rows()
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows + [dict(rows[0])])
        self.assertIn("duplicate", str(caught.exception))

    def test_missing_results_rejected(self):
        report = compare.compare(modern_rows()[:-1])
        self.assertEqual(1, report["missing"])
        self.assertFalse(report["complete"])
        self.assertFalse(report["quality_pass"])
        self.assertTrue(any("missing" in why for why in report["rejections"]))

    def test_expected_model_set_required(self):
        rows = [row for row in modern_rows() if row["model"] == sessions.MODELS[0]]
        report = compare.compare(rows)
        self.assertFalse(report["provenance_pass"])
        self.assertTrue(
            any("model set" in error for error in report["provenance"]["errors"])
        )
        self.assertFalse(report["quality_pass"])

    def test_invalid_token_counts_rejected(self):
        for field in (
            {"reasoning": -1},
            {"output": True},
            {"steps": 0},
            {"input_including_cache": 0},
        ):
            with self.subTest(field=field):
                report = compare.compare(changed(modern_rows(), **field))
                self.assertFalse(report["complete"])
                self.assertFalse(report["quality_pass"])
        rows = modern_rows()
        del rows[0]["reasoning"]
        report = compare.compare(rows)
        self.assertFalse(report["complete"])
        self.assertTrue(
            any("usage records" in why for why in report["rejections"])
        )

    def test_impossible_cache_accounting_rejected(self):
        for field in (
            {"input_uncached": 2},
            {"first_input": 2},
            {"first_input": 0},
        ):
            with self.subTest(field=field):
                report = compare.compare(changed(modern_rows(), **field))
                self.assertFalse(report["complete"])
                self.assertFalse(report["quality_pass"])

    def test_failed_model_response_rejected(self):
        rows = changed(modern_rows(), passed=False, failure="TimeoutExpired")
        report = compare.compare(rows)
        self.assertFalse(report["complete"])
        self.assertFalse(report["quality_pass"])
        self.assertEqual({"TimeoutExpired": 1}, report["errors"])
        self.assertTrue(
            any("failed model responses" in why for why in report["rejections"])
        )

    def test_missing_or_paid_cost_rejected(self):
        rows = modern_rows()
        del rows[0]["reported_cost"]
        self.assertFalse(compare.compare(rows)["complete"])
        for cost in (0.001, None, False):
            with self.subTest(cost=cost):
                report = compare.compare(changed(modern_rows(), reported_cost=cost))
                self.assertFalse(report["complete"])
                self.assertFalse(report["quality_pass"])

    def test_unexpected_paid_usage_rejected(self):
        report = compare.compare(changed(modern_rows(), reported_cost=0.002))
        self.assertFalse(report["complete"])
        self.assertFalse(report["quality_pass"])

    def test_incomplete_usage_records_rejected(self):
        rows = modern_rows()
        del rows[1]["mcp_failures"]
        self.assertFalse(compare.compare(rows)["complete"])
        for field in (
            {"mcp_failures": {"bad": 1}},
            {"mcp_repeats": 2},
            {"calls": [["read"]]},
            {"calls": "not-a-list"},
            {"used_mcp": False},
        ):
            with self.subTest(field=field):
                report = compare.compare(changed(modern_rows(), index=1, **field))
                self.assertFalse(report["complete"])
                self.assertFalse(report["quality_pass"])

    def test_unexpected_mcp_calls_in_native_baseline_rejected(self):
        rows = changed(
            modern_rows(),
            mcp_calls=1,
            mcp_errors=0,
            used_mcp=True,
            mcp_failures={},
            mcp_repeats=0,
        )
        report = compare.compare(rows)
        self.assertTrue(report["complete"])
        self.assertFalse(report["quality_pass"])
        self.assertTrue(
            any("native baseline" in why for why in report["rejections"])
        )
        rows = changed(modern_rows(), calls=[["tokensaver_condense", "completed"]])
        report = compare.compare(rows)
        self.assertFalse(report["quality_pass"])
        self.assertTrue(
            any("native baseline" in why for why in report["rejections"])
        )

    def test_incorrect_task_family_assignment_rejected(self):
        rows = changed(modern_rows(), family="other")
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("family", str(caught.exception))

    def test_mixed_legacy_and_modern_formats_rejected(self):
        rows = modern_rows()
        for key in provenance.PROVENANCE_KEYS:
            rows[0].pop(key, None)
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("mixed legacy and modern", str(caught.exception))
        rows = modern_rows()
        del rows[0]["binary_sha256"]
        with self.assertRaises(ValueError) as caught:
            compare.compare(rows)
        self.assertIn("incomplete benchmark provenance", str(caught.exception))

    def test_new_release_claim_requires_explicit_fixture_verification(self):
        rows = modern_rows()
        for row in rows:
            row.pop("fixture_verified")
        report = compare.compare(rows)
        self.assertTrue(report["complete"])
        self.assertTrue(report["provenance_pass"])
        self.assertFalse(report["fixture_integrity"])
        self.assertFalse(report["acceptance"]["fixture_integrity"])
        self.assertTrue(
            any("fixture integrity" in item for item in report["rejections"])
        )
        rows = modern_rows()
        rows[3]["fixture_verified"] = False
        report = compare.compare(rows)
        self.assertFalse(report["acceptance"]["fixture_integrity"])
        with self.assertRaises(ValueError):
            rows = modern_rows()
            rows[0]["fixture_verified"] = 1
            compare.compare(rows)

    def test_legacy_recordings_readable_but_not_release_qualified(self):
        rows = modern_rows()
        for row in rows:
            for key in provenance.PROVENANCE_KEYS:
                row.pop(key, None)
        report = compare.compare(rows)
        self.assertEqual("legacy", report["provenance"]["format"])
        self.assertFalse(report["provenance_pass"])
        self.assertTrue(
            any("legacy" in error for error in report["provenance"]["errors"])
        )
        self.assertTrue(report["complete"])
        self.assertTrue(report["quality_pass"])

    def test_benchmark_or_configuration_drift_not_release_qualified(self):
        for field in ("benchmark_sha256", "configuration_sha256"):
            with self.subTest(field=field):
                rows = modern_rows()
                for row in rows:
                    row[field] = "9" * 64
                report = compare.compare(rows)
                self.assertFalse(report["provenance_pass"])
                self.assertTrue(
                    any(field in error for error in report["provenance"]["errors"])
                )

    def test_provenance_hashing_excludes_credentials(self):
        first = {
            "model": "m",
            "api_key": "secret-one",
            "nested": {"password": "pw", "limit": 5, "header": "Bearer abcdefgh"},
            "endpoint": "https://user:pass@example.test/v1",
            "opaque": "x" * 32,
        }
        second = {
            "model": "m",
            "api_key": "secret-two",
            "nested": {"password": "other", "limit": 5, "header": "Bearer zyxwvuts"},
            "endpoint": "https://a:b@example.test/v1",
            "opaque": "y" * 40,
        }
        self.assertEqual(
            provenance.configuration_digest(first),
            provenance.configuration_digest(second),
        )
        clean = provenance.sanitize_configuration(first)
        self.assertEqual("[redacted]", clean["opaque"])
        self.assertEqual("x" * 31, provenance.sanitize_configuration("x" * 31))
        text = provenance.canonical_json(clean)
        for secret in (
            "secret-one",
            "pw",
            "abcdefgh",
            "user:pass",
            first["opaque"],
        ):
            self.assertNotIn(secret, text)
        self.assertEqual(5, clean["nested"]["limit"])
        model = {"models": list(sessions.MODELS)}
        self.assertEqual(model, provenance.sanitize_configuration(model))
        self.assertNotIn(
            str(Path.home()),
            provenance.canonical_json(sessions.benchmark_configuration()),
        )

    def test_trial_records_complete_provenance(self):
        study = provenance.study_provenance(
            run_id=provenance.new_run_id(),
            git_commit="c" * 40,
            binary_sha256="b" * 64,
            benchmark_sha256=sessions.benchmark_sha256(),
            configuration_sha256=sessions.configuration_sha256(),
            client_version="opencode 2.4.6",
        )
        result = {
            "answer": "light 6",
            "calls": [],
            "first_input": 1,
            "input_including_cache": 1,
            "input_uncached": 1,
            "output": 1,
            "reasoning": 1,
            "steps": 1,
            "reported_cost": 0,
        }
        usage = {
            "calls": 0,
            "errors": 0,
            "failures": {},
            "repeated_calls": 0,
        }
        with (
            patch.object(sessions, "run", return_value=dict(result)),
            patch.object(sessions, "project_usage", return_value=usage),
        ):
            row = sessions.trial(
                (sessions.MODELS[0], 23, 0, False), Path("x"), {}, study=study
            )
        for key in provenance.PROVENANCE_KEYS:
            self.assertIn(key, row)
        fixture, prompt = sessions.expected_provenance(23, False)
        self.assertEqual(fixture, row["fixture_sha256"])
        self.assertEqual(prompt, row["prompt_sha256"])
        self.assertEqual(study["run_id"], row["run_id"])
        self.assertTrue(row["timestamp"].endswith("Z"))
        provenance.validate_modern([row])


if __name__ == "__main__":
    unittest.main()
