"""Bug conditions for retry telemetry meaning and unknown values.

Each test states the required behavior, so it fails while the defect exists.
"""

import unittest
from pathlib import Path
from unittest.mock import patch

import opencode_focus as local
import opencode_focus_pilot as pilot
import opencode_restricted_native as restricted
import repairs
import session_cost
import sessions
from test_sessions_integrity import ok_result

SPLIT = ("mcp_repeat_failures", "mcp_repeated_successes", "mcp_followup_successes")


def report(**changes):
    """One analytics total in which every telemetry figure is distinct."""
    base = {
        "calls": 6,
        "errors": 2,
        "failures": {"not-found": 2},
        "repeated_calls": 4,
        "repeated_successful_calls": 3,
        "repeated_failed_calls": 1,
        "recovered_calls": 2,
        "telemetry_calls": 6,
    }
    base.update(changes)
    return base


def session_runner():
    with patch.object(sessions, "run", return_value=ok_result("dark 9")):
        return sessions.trial((sessions.MODELS[0], 22, 0, True), Path("x"), {})


def pilot_runner():
    with (
        patch.object(sessions, "run", return_value=ok_result("dark 9")),
        patch.object(local, "config", return_value={}),
        patch.object(repairs, "digest", return_value="same"),
    ):
        model, i = pilot.FIX
        return pilot.trial(Path("x"), {}, model, i, "focus")


def restricted_runner():
    with (
        patch.object(sessions, "run", return_value=ok_result("dark 9")),
        patch.object(restricted, "config", return_value={}),
        patch.object(repairs, "digest", return_value="same"),
    ):
        return restricted.trial(Path("x"), {}, sessions.MODELS[0], 22, 0, "focus")


RUNNERS = (session_runner, pilot_runner, restricted_runner)


def record(runner, usage):
    with patch.object(sessions, "project_usage", return_value=usage):
        row = runner()
    if "mcp_calls" not in row:
        raise AssertionError(f"runner recorded no telemetry: {row.get('failure')}")
    return row


class FieldMeaningTests(unittest.TestCase):
    def test_every_runner_follows_one_contract(self):
        """**Validates: Requirements 2.5**"""
        want = {
            "mcp_telemetry_version": 2,
            "mcp_calls": 6,
            "mcp_errors": 2,
            "mcp_repeats": 4,
            "mcp_repeat_failures": 1,
            "mcp_repeated_successes": 3,
            "mcp_followup_successes": 2,
        }
        for runner in RUNNERS:
            with self.subTest(runner=runner.__name__):
                row = record(runner, report())
                self.assertEqual(want, {key: row.get(key) for key in want})

    def test_interim_row_has_an_unknown_all_repeat_count(self):
        """**Validates: Requirements 2.5**"""
        # The interim runner stored the failure-only count in mcp_repeats.
        row = {
            "input": 10,
            "output": 1,
            "total": 11,
            "mcp_errors": 1,
            "mcp_repeats": 1,
            "mcp_repeat_failures": 1,
            "mcp_repeated_successes": 2,
        }
        self.assertIsNone(session_cost.complete(row)["repeated_attempts"])


class UnknownValueTests(unittest.TestCase):
    def assert_unknown(self, row, keys):
        for key in keys:
            self.assertIsNone(row.get(key), f"{key} was recorded for an unknown value")

    def test_unreported_measurements_are_not_recorded_as_zero(self):
        """**Validates: Requirements 2.6**"""
        usage = {"calls": 2, "errors": 0, "failures": {}}
        for runner in RUNNERS:
            with self.subTest(runner=runner.__name__):
                try:
                    row = record(runner, dict(usage))
                except AssertionError as err:
                    self.fail(str(err))
                self.assert_unknown(row, ("mcp_repeats", *SPLIT))

    def test_records_without_versioned_events_have_an_unknown_split(self):
        """**Validates: Requirements 2.6**"""
        usage = report(
            repeated_successful_calls=0,
            repeated_failed_calls=0,
            recovered_calls=0,
            telemetry_calls=0,
        )
        for runner in RUNNERS:
            with self.subTest(runner=runner.__name__):
                row = record(runner, dict(usage))
                self.assert_unknown(row, SPLIT)
                # The all-repeat count does not depend on the event version.
                self.assertEqual(4, row.get("mcp_repeats"))

    def test_summary_of_unrecorded_attempts_is_not_zero(self):
        """**Validates: Requirements 2.6**"""
        sums = session_cost.summarize([{"input": 10, "output": 1, "total": 11}])
        for key in ("failed_attempts", "repeated_attempts"):
            with self.subTest(key=key):
                self.assertIsNone(sums.get(key))


if __name__ == "__main__":
    unittest.main()
