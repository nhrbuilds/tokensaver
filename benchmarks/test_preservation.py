"""Behavior that the integrity and telemetry fixes must keep.

Every test passes before the fixes and must keep passing after them.
"""

import hashlib
import inspect
import json
import random
import unittest
from pathlib import Path
from unittest.mock import patch

import compare
import provenance
import session_cost
import sessions
import workflow_coverage as wc
from test_integrity_bug_conditions import clean_rows
from test_release_gate import offline_rows
from test_sessions_integrity import ok_result, usage
from test_workflow_coverage import row as workflow_row

BASE = Path(__file__).resolve().parent
METERED = (
    "first_input",
    "input_including_cache",
    "input_uncached",
    "output",
    "reasoning",
    "steps",
    "reported_cost",
)
EXPECTED_EDITS = ("price * count + fee", "(price - fee) * count")


def edit_tasks():
    """Every task whose grader writes billing.py, with its correct reply."""
    for i in sessions.TASKS:
        if i < len(sessions.EDITS):
            yield i, "return " + sessions.EDITS[i][3]
        elif sessions.FAMILIES[i] == "implementation":
            yield i, "return " + EXPECTED_EDITS[i % 2]


class CleanTrialTests(unittest.TestCase):
    def test_edit_graded_trials_are_accepted_in_both_arms(self):
        """**Validates: Requirements 3.1**"""
        real_check = sessions.check_edit
        integrity = {}
        for task, answer in edit_tasks():
            for enabled in (False, True):
                edited = []

                def check(path, *args, edited=edited):
                    before = path.read_text()
                    result = real_check(path, *args)
                    edited.append(path.read_text() != before)
                    return result

                with (
                    self.subTest(task=task, enabled=enabled),
                    patch.object(sessions, "check_edit", check),
                    patch.object(sessions, "run", return_value=ok_result(answer)),
                    patch.object(sessions, "project_usage", return_value=usage()),
                ):
                    row = sessions.trial(
                        (sessions.MODELS[0], task, 0, enabled), Path("x"), {}
                    )
                    self.assertEqual([True], edited, "grader did not edit billing.py")
                    self.assertTrue(row["passed"], row)
                    self.assertIs(True, row["fixture_verified"])
                    self.assertEqual([], row["fixture_changes"])
                    self.assertNotIn("failure", row)
                    integrity[task, enabled] = {
                        key: row[key]
                        for key in (
                            "passed",
                            "format_ok",
                            "fixture_verified",
                            "fixture_changes",
                        )
                    }
        rows = clean_rows()
        for row in rows:
            row.update(integrity.get((row["task"], row["enabled"]), {}))
        report = compare.release_gate(offline_rows(), rows)
        self.assertTrue(report["suite_pass"], report["rejections"])

    def test_explicitly_unmodified_record_is_accepted(self):
        """**Validates: Requirements 3.1**"""
        rows = clean_rows()
        for row in rows:
            row["fixture_modified"] = False
        report = compare.release_gate(offline_rows(), rows)
        self.assertTrue(report["suite_pass"], report["rejections"])


class DisqualifiedTrialTests(unittest.TestCase):
    def test_disqualification_keeps_usage_and_failure_details(self):
        """**Validates: Requirements 3.2**"""
        rng = random.Random(32)
        clean = clean_rows()
        groups = compare.compare(clean)["groups"]
        for _ in range(100):
            index = rng.randrange(len(clean))
            defect = rng.choice(
                (
                    {"fixture_verified": False},
                    {
                        "fixture_verified": False,
                        "fixture_changes": ["theme.ini"],
                        "failure": "fixture_modified",
                        "passed": clean[index]["passed"],
                    },
                )
            )
            rows = [dict(row) for row in clean]
            rows[index].update(defect)
            before = json.dumps(rows, sort_keys=True)
            report = compare.release_gate(offline_rows(), rows)
            self.assertFalse(report["suite_pass"])
            self.assertEqual(before, json.dumps(rows, sort_keys=True))
            self.assertEqual(groups, report["groups"])
            if "failure" in defect:
                self.assertEqual({"fixture_modified": 1}, report["errors"])

    def test_tampered_trial_keeps_every_metered_value(self):
        """**Validates: Requirements 3.2**"""
        rng = random.Random(33)
        for _ in range(20):
            values = {key: rng.randrange(1, 10_000) for key in METERED}
            result = {"answer": "dark 9", "calls": [["read", "completed"]], **values}

            def mutating(root, model, prompt, env=None, result=result):
                (root / "theme.ini").write_text("mode=light\nsize=6\n")
                return dict(result)

            with (
                patch.object(sessions, "run", side_effect=mutating),
                patch.object(sessions, "project_usage", return_value=usage()),
            ):
                row = sessions.trial((sessions.MODELS[0], 22, 0, False), Path("x"), {})
            self.assertEqual("fixture_modified", row["failure"])
            self.assertEqual(values, {key: row[key] for key in METERED})
            self.assertEqual("dark 9", row["answer"])
            self.assertEqual([["read", "completed"]], row["calls"])


class LegacyRecordingTests(unittest.TestCase):
    NEWER = (
        "fixture_verified",
        "fixture_changes",
        "mcp_telemetry_version",
        "mcp_repeat_failures",
        "mcp_repeated_successes",
        "mcp_followup_successes",
        "mcp_repeats",
        "mcp_failures",
    )

    def test_rows_without_newer_fields_are_read_but_never_qualify(self):
        """**Validates: Requirements 3.3**"""
        rows = clean_rows()
        for row in rows:
            for key in (*provenance.PROVENANCE_KEYS, *self.NEWER):
                row.pop(key, None)
        report = compare.release_gate(offline_rows(), rows)
        self.assertEqual("legacy", report["provenance"]["format"])
        self.assertEqual(len(rows), report["attempts"])
        self.assertTrue(report["complete"], report["rejections"])
        self.assertFalse(report["suite_pass"])
        self.assertFalse(report["acceptance"]["verified_provenance"])
        self.assertFalse(report["acceptance"]["fixture_integrity"])
        self.assertEqual(len(rows), session_cost.summarize(rows)["sessions"])

    def test_checked_in_historical_recording_is_readable(self):
        """**Validates: Requirements 3.3**"""
        rows = json.loads((BASE / "opencode-subq-study.json").read_text())["rows"]
        sums = session_cost.summarize(rows)
        self.assertEqual(len(rows), sums["sessions"])
        self.assertEqual(
            sum(
                r["input_including_cache"] + r["output"] + r["reasoning"] for r in rows
            ),
            sums["total"],
        )
        self.assertEqual(404, wc.mcp_historical()["calls"])


class JSONShapeTests(unittest.TestCase):
    """Existing names keep compatible types. New names may be added."""

    def assert_shape(self, want, got):
        for key, kind in want.items():
            with self.subTest(field=key):
                self.assertIn(key, got)
                self.assertIs(kind, type(got[key]))

    def test_trial_record_fields(self):
        """**Validates: Requirements 3.7**"""
        report = {
            "calls": 3,
            "errors": 1,
            "failures": {"not-found": 1},
            "repeated_calls": 2,
            "repeated_successful_calls": 1,
            "repeated_failed_calls": 1,
            "recovered_calls": 1,
            "telemetry_calls": 3,
        }
        with (
            patch.object(sessions, "run", return_value=ok_result("dark 9")),
            patch.object(sessions, "project_usage", return_value=report),
        ):
            row = sessions.trial((sessions.MODELS[0], 22, 0, True), Path("x"), {})
        self.assert_shape(
            {
                "model": str,
                "family": str,
                "task": int,
                "repeat": int,
                "enabled": bool,
                "fixture_verified": bool,
                "fixture_changes": list,
                "calls": list,
                "answer": str,
                "first_input": int,
                "input_including_cache": int,
                "input_uncached": int,
                "output": int,
                "reasoning": int,
                "steps": int,
                "reported_cost": int,
                "seconds": float,
                "passed": bool,
                "format_ok": bool,
                "used_mcp": bool,
                "mcp_calls": int,
                "mcp_errors": int,
                "mcp_failures": dict,
                "mcp_repeats": int,
                "mcp_repeat_failures": int,
                "mcp_repeated_successes": int,
            },
            row,
        )

    def test_comparison_report_fields(self):
        """**Validates: Requirements 3.7**"""
        report = compare.release_gate(offline_rows(), clean_rows())
        self.assert_shape(
            {
                "attempts": int,
                "missing": int,
                "errors": dict,
                "provenance": dict,
                "provenance_pass": bool,
                "groups": list,
                "regressions": list,
                "format_regressions": list,
                "coverage_pass": bool,
                "overall_pass": bool,
                "complete": bool,
                "session_input_reduction": float,
                "workflows": dict,
                "workflow_coverage": float,
                "baseline_tokens": int,
                "enabled_tokens": int,
                "overall_reduction": float,
                "first_input_floor": int,
                "maximum_reduction_with_same_first_inputs": float,
                "wins_without_usage": int,
                "fixture_integrity": bool,
                "acceptance": dict,
                "quality_pass": bool,
                "output_pass": bool,
                "suite_pass": bool,
                "rejections": list,
            },
            report,
        )

    def test_session_cost_fields(self):
        """**Validates: Requirements 3.7**"""
        row = {
            "input": 10,
            "cache_read": 4,
            "output": 2,
            "total": 12,
            "mcp_errors": 1,
            "mcp_repeats": 1,
        }
        tokens = dict.fromkeys(
            ("cached_input", "uncached_input", "output", "reasoning", "total"), int
        )
        attempts = {"failed_attempts": int, "repeated_attempts": int}
        self.assert_shape(
            {"shape": str, "reasoning_in_output": bool, **tokens, **attempts},
            session_cost.complete(row),
        )
        self.assert_shape(
            {"sessions": int, **tokens, **attempts}, session_cost.summarize([row])
        )


class OfficialStudyTests(unittest.TestCase):
    def test_study_shape_is_required(self):
        """**Validates: Requirements 3.8**"""
        self.assertEqual(24, len(sessions.TASKS))
        self.assertEqual(2, len(sessions.MODELS))
        self.assertEqual(10, len(set(sessions.FAMILIES)))
        rows = clean_rows()
        self.assertEqual(24 * 3 * 2 * 2, len(rows))
        for key, value in (
            ("task", 23),
            ("repeat", 2),
            ("model", sessions.MODELS[1]),
            ("enabled", False),
        ):
            with self.subTest(dimension=key):
                short = [row for row in rows if row[key] != value]
                report = compare.release_gate(offline_rows(), short)
                self.assertFalse(report["complete"])
                self.assertFalse(report["suite_pass"])


class FamilyPresenceTests(unittest.TestCase):
    def test_family_presence_counts_any_successful_task(self):
        """**Validates: Requirements 3.9**"""
        rng = random.Random(39)
        for _ in range(100):
            rows, present = [], set()
            for task in range(rng.randrange(1, 20)):
                family = rng.choice(sorted(wc.TASK_FAMILY))
                ok = rng.random() < 0.4
                rows.append(workflow_row(task, False, family=family))
                rows.append(workflow_row(task, True, family=family, passed=ok))
                if ok:
                    present.add(wc.TASK_FAMILY[family])
            want = sum(wc.WORKFLOW_WEIGHTS[name] for name in present)
            self.assertEqual(want, wc.measure(rows)["weighted_coverage"])


def tree_digest(paths):
    digest = hashlib.sha256()
    for path in sorted(paths):
        digest.update(path.relative_to(BASE).as_posix().encode() + b"\0")
        digest.update(hashlib.sha256(path.read_bytes()).digest())
    return digest.hexdigest()


class FrozenEvidenceTests(unittest.TestCase):
    def test_holdout_recordings_are_unchanged(self):
        """**Validates: Requirements 3.10**"""
        names = ("", "-after-b6", "-first", "-fresh", "-suite", "-unseen")
        self.assertEqual(
            "d75809846cef1080b47f39bebd847f5c81592caff26240d51873db674b2ee558",
            tree_digest(BASE / f"holdout{name}.json" for name in names),
        )

    def test_regression_records_are_unchanged(self):
        """**Validates: Requirements 3.10**"""
        root = BASE / "regressions"
        files = [root / "manifest.json"]
        files += [
            path
            for path in root.glob("*/**/*")
            if path.is_file() and "__pycache__" not in path.parts
        ]
        self.assertEqual(
            "ec6292b2f87fc013658b69cda5a226b34ce380e13c39b0ba892674c3968edb59",
            tree_digest(files),
        )

    def test_session_graders_are_unchanged(self):
        """**Validates: Requirements 3.10**"""
        source = "".join(
            inspect.getsource(grader)
            for grader in (
                sessions.grade,
                sessions.clean_answer,
                sessions.calculate,
                sessions.check_edit,
            )
        )
        self.assertEqual(
            "b502620484cecf3af139d5b3b97bc845cd4a5df36e8d9937ca638727da2cbf00",
            hashlib.sha256(source.encode()).hexdigest(),
        )


if __name__ == "__main__":
    unittest.main()
