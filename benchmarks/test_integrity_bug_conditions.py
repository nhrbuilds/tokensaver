"""Bug conditions for fixture integrity and retry telemetry qualification.

Each test states the required behavior, so it fails while the defect exists.
"""

import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import compare
import sessions
from test_release_gate import offline_rows, session_rows
from test_sessions_integrity import ok_result, usage

ARMS = (False, True)
ABSENT = object()


def clean_rows():
    """A qualifying recording that states every integrity and retry field."""
    rows = session_rows()
    for row in rows:
        row.update(
            fixture_changes=[],
            mcp_telemetry_version=2,
            mcp_repeat_failures=0,
            mcp_repeated_successes=0,
            mcp_followup_successes=0,
        )
    return rows


class QualificationCase(unittest.TestCase):
    def setUp(self):
        self.offline = offline_rows()
        self.rows = clean_rows()
        # Guards against a case failing for a reason unrelated to the defect.
        report = compare.release_gate(self.offline, self.rows)
        self.assertTrue(report["suite_pass"], report["rejections"])

    def assert_disqualified(self, enabled, fields):
        rows = [dict(row) for row in self.rows]
        row = next(row for row in rows if row["enabled"] is enabled)
        for key, value in fields.items():
            if value is ABSENT:
                del row[key]
            else:
                row[key] = value
        report = compare.release_gate(self.offline, rows)
        self.assertFalse(report["suite_pass"], "release gate passed the record")


class ContradictoryIntegrityTests(QualificationCase):
    def test_contradictory_or_malformed_integrity_never_qualifies(self):
        """**Validates: Requirements 2.1**"""
        cases = {
            "modified true": {"fixture_modified": True},
            "modified string": {"fixture_modified": "true"},
            "modified one": {"fixture_modified": 1},
            "changes nonempty": {"fixture_changes": ["theme.ini"]},
            "changes string": {"fixture_changes": "theme.ini"},
            "changes empty string": {"fixture_changes": ""},
            "changes mapping": {"fixture_changes": {}},
            "changes null": {"fixture_changes": None},
            "changes false": {"fixture_changes": False},
            "changes absent": {"fixture_changes": ABSENT},
        }
        for enabled in ARMS:
            for name, fields in cases.items():
                with self.subTest(case=name, enabled=enabled):
                    self.assert_disqualified(enabled, fields)


class ImpossibleRetryCountTests(QualificationCase):
    def test_impossible_retry_counts_never_qualify(self):
        """**Validates: Requirements 2.4**"""
        # The clean enabled row has one call and no errors; native has none.
        cases = {
            "500 repeated failures and successes": {
                "mcp_repeat_failures": 500,
                "mcp_repeated_successes": 500,
            },
            "repeat failure without error or repeat": {"mcp_repeat_failures": 1},
            "repeated success without repeat": {"mcp_repeated_successes": 1},
            "follow-up success without error": {"mcp_followup_successes": 1},
            "negative repeat failures": {"mcp_repeat_failures": -1},
            "boolean repeated successes": {"mcp_repeated_successes": False},
            "float follow-up successes": {"mcp_followup_successes": 0.0},
        }
        for enabled in ARMS:
            for name, fields in cases.items():
                with self.subTest(case=name, enabled=enabled):
                    self.assert_disqualified(enabled, fields)


@unittest.skipIf(
    not hasattr(os, "geteuid") or os.geteuid() == 0,
    "needs POSIX permissions enforced for the current user",
)
class UnreadableFixtureTests(unittest.TestCase):
    def test_path_unreadable_before_and_after_is_unverified(self):
        """**Validates: Requirements 2.2**"""
        real_task = sessions.task

        def seal_file(root):
            path = root / "sealed.txt"
            path.write_text("sealed\n")
            return path

        def seal_directory(root):
            path = root / "sealed"
            path.mkdir()
            (path / "inner.txt").write_text("sealed\n")
            return path

        for seal in (seal_file, seal_directory):
            for enabled in ARMS:
                with (
                    self.subTest(path=seal.__name__, enabled=enabled),
                    tempfile.TemporaryDirectory() as keep,
                ):
                    sealed = []

                    def task_with_sealed_path(root, i, seal=seal, sealed=sealed):
                        result = real_task(root, i)
                        path = seal(Path(root))
                        sealed.append((path, path.stat().st_mode))
                        path.chmod(0)
                        return result

                    def usage_then_unseal(*args, sealed=sealed):
                        # Runs after both snapshots, so cleanup can proceed.
                        for path, mode in sealed:
                            path.chmod(mode)
                        return usage()

                    with (
                        patch.object(sessions, "task", task_with_sealed_path),
                        patch.object(sessions, "run", return_value=ok_result("dark 9")),
                        patch.object(sessions, "project_usage", usage_then_unseal),
                    ):
                        row = sessions.trial(
                            (sessions.MODELS[0], 22, 0, enabled), Path(keep), {}
                        )
                    self.assertFalse(
                        row["fixture_verified"],
                        f"verified despite unreadable path: {row}",
                    )


if __name__ == "__main__":
    unittest.main()
