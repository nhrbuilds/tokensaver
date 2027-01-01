"""Validate recorded structured edits without contacting clients."""

import unittest
from unittest.mock import patch

import structured as study


class StructuredTests(unittest.TestCase):
    def test_complete_reports(self):
        scores = study.report(study.recorded())
        self.assertEqual(scores["all"]["initial"]["pairs"], 6)
        self.assertEqual(scores["original"]["roles"]["passed"], [3, 3])
        self.assertEqual(scores["combined"]["roles"]["passed"], [3, 2])
        self.assertEqual(scores["all"]["initial"]["regressions"], 1)
        self.assertEqual(scores["all"]["roles"]["regressions"], 1)
        self.assertEqual(scores["all"]["review"]["passed"], [6, 6])
        self.assertEqual(scores["all"]["review"]["tokens"], [203179, 37904])
        self.assertEqual(
            scores["all"]["review"]["excluding_cache_reads"], [44152, 37904]
        )
        self.assertEqual(scores["all"]["review"]["saved_at_least_90"], 0)
        self.assertEqual(scores["original"]["roles"]["tokens"][0], 72998)
        self.assertLess(
            scores["all"]["roles"]["saved_with_native_fallback"],
            scores["all"]["roles"]["saved_percent"],
        )

    def test_missing_or_misleading_rows(self):
        for arm in ("initial", "native", "roles", "review"):
            for action in ("omit", "duplicate", "change", "flip"):
                data = study.recorded()
                rows = data[arm]
                if action == "omit":
                    rows.pop()
                elif action == "duplicate":
                    rows.append(rows[0])
                elif action == "change":
                    rows[0]["fixture"] = "foreign"
                else:
                    rows[0]["enabled"] = not rows[0]["enabled"]
                with (
                    self.subTest(arm=arm, action=action),
                    self.assertRaises(ValueError),
                ):
                    study.report(data)

    def test_require_behavior_and_mutations(self):
        for key, value in (
            ("behavior", False),
            ("new_test", False),
            ("detected", [True, True, False]),
            ("detected", [True] * 2),
            ("detected", [1, 1, 1]),
        ):
            data = study.recorded()
            data["native"][0]["checks"][key] = value
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                study.report(data)
        for field, value in (
            ("format", "array"),
            ("tools", ["file_change"]),
            ("total", 0),
            ("cache_read", -1),
            ("effort", "medium"),
        ):
            data = study.recorded()
            data["review"][0][field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                study.report(data)

    @patch("structured.subprocess.run")
    def test_runtime_errors_are_not_detected_mutations(self, run):
        case = study.project(study.new_edits.CASES[0])
        run.return_value.stdout = b"FAIL"
        run.return_value.returncode = 1
        self.assertFalse(study.check_script("project", case, b"FAIL"))
        run.return_value.returncode = 0
        self.assertTrue(study.check_script("project", case, b"FAIL"))
        self.assertFalse(study.check_script("project", case, b"PASS"))
