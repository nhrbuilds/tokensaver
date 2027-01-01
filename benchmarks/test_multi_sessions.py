"""Offline fixtures and graders for the multi-name paired study."""

import tempfile
import unittest
from pathlib import Path

import multi_sessions


class MultiSessionTests(unittest.TestCase):
    def test_cases_have_distinct_names_and_no_file_hints(self):
        cases = multi_sessions.library_cases()
        self.assertEqual(
            [case.client for case in cases], ["codex", "claude", "opencode"]
        )
        for case in cases:
            self.assertEqual(len(case.names), 2)
            self.assertNotIn(".py", case.task)
            self.assertNotIn(".go", case.task)
            self.assertTrue(all(name in case.task for name in case.names))

    def test_runtime_oracles(self):
        for case in multi_sessions.library_cases():
            with self.subTest(case=case.name), tempfile.TemporaryDirectory() as temp:
                root = Path(temp) / "project"
                multi_sessions.write_project(root, case)
                self.assertEqual(multi_sessions.verify(case, root), case.expected)

    def test_rejects_substring_match_without_the_other_definition(self):
        case = multi_sessions.library_cases()[1]._replace(
            sources={
                "demo.py": "def is_relative_to(): return True\ndef relative_to(): return 42"
            }
        )
        actual = {("demo.py", 1): "def is_relative_to(): return True"}
        with self.assertRaisesRegex(ValueError, "missing relative_to"):
            multi_sessions.check_bodies(case, actual)
        actual["demo.py", 2] = "def relative_to(): return 42"
        multi_sessions.check_bodies(case, actual)

    def test_strict_exact_grading(self):
        expected = "one two"
        self.assertTrue(multi_sessions.grade(expected + "\n", expected))
        self.assertFalse(multi_sessions.grade("Answer: " + expected, expected))


if __name__ == "__main__":
    unittest.main()
