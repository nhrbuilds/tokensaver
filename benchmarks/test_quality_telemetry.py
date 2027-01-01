"""An opencode_quality trial records telemetry that conforms to the contract.

The client and the analytics query are mocked, so no model or binary runs.
"""

import unittest
from unittest import mock

import opencode_quality as q
import telemetry

USAGE = {
    "calls": 5,
    "errors": 2,
    "failures": {"arguments": 2},
    "repeated_calls": 3,
    "repeated_successful_calls": 2,
    "repeated_failed_calls": 1,
    "recovered_calls": 1,
    "telemetry_calls": 5,
}
SPLIT = ("mcp_repeat_failures", "mcp_repeated_successes", "mcp_followup_successes")


def record(usage):
    reply = {"answer": "90", "calls": []}
    with (
        mock.patch.object(q.local, "config", return_value={}),
        mock.patch.object(q.sessions, "run", return_value=reply),
        mock.patch.object(q.sessions, "project_usage", return_value=usage),
    ):
        return q.trial("unused", {}, "mock/model", 6, 0, "focus")


class QualityTrialTelemetryTests(unittest.TestCase):
    def test_trial_record_follows_the_contract(self):
        row = record(dict(USAGE))
        self.assertNotIn("failure", row)
        self.assertTrue(telemetry.validate(row))
        self.assertEqual(telemetry.VERSION, row["mcp_telemetry_version"])
        self.assertEqual(3, row["mcp_repeats"])
        self.assertEqual([1, 2, 1], [row[key] for key in SPLIT])

    def test_unversioned_calls_leave_the_split_unknown(self):
        row = record(dict(USAGE, telemetry_calls=4))
        self.assertNotIn("failure", row)
        self.assertTrue(telemetry.validate(row))
        for key in SPLIT:
            self.assertNotIn(key, row)


if __name__ == "__main__":
    unittest.main()
