import unittest

import telemetry

USAGE = {
    "calls": 6,
    "errors": 2,
    "failures": {"not-found": 2},
    "repeated_calls": 4,
    "repeated_successful_calls": 3,
    "repeated_failed_calls": 1,
    "recovered_calls": 2,
    "telemetry_calls": 6,
}
SPLIT = ("mcp_repeat_failures", "mcp_repeated_successes", "mcp_followup_successes")


class FromUsageTests(unittest.TestCase):
    def test_partly_versioned_calls_omit_the_split(self):
        row = telemetry.from_usage(dict(USAGE, telemetry_calls=5))
        self.assertEqual(4, row["mcp_repeats"])
        for key in SPLIT:
            self.assertNotIn(key, row)

    def test_no_calls_is_a_complete_measurement(self):
        usage = dict.fromkeys(USAGE, 0)
        usage["failures"] = {}
        row = telemetry.from_usage(usage)
        self.assertEqual([0, 0, 0], [row[key] for key in SPLIT])
        self.assertTrue(telemetry.validate(row))


class ValidateTests(unittest.TestCase):
    def test_accepts_full_and_split_free_records(self):
        row = telemetry.from_usage(USAGE)
        self.assertTrue(telemetry.validate(row))
        for key in SPLIT:
            del row[key]
        self.assertTrue(telemetry.validate(row))

    def test_rejects_impossible_and_malformed_records(self):
        good = telemetry.from_usage(USAGE)
        for change in (
            {"mcp_errors": 7},
            {"mcp_repeats": 7},
            {"mcp_repeat_failures": 3},
            {"mcp_repeated_successes": 4},
            {"mcp_followup_successes": 3},
            {"mcp_failures": {"not-found": 1}},
            {"mcp_failures": None},
            {"mcp_calls": True},
            {"mcp_repeats": -1},
            {"mcp_repeats": 4.0},
            {"mcp_repeat_failures": None},
        ):
            with self.subTest(change=change):
                self.assertFalse(telemetry.validate({**good, **change}))
        del good["mcp_calls"]
        self.assertFalse(telemetry.validate(good))


class InterpretTests(unittest.TestCase):
    def test_interim_row_has_unknown_all_repeats(self):
        row = {
            "mcp_repeats": 1,
            "mcp_repeat_failures": 1,
            "mcp_repeated_successes": 2,
        }
        self.assertIsNone(telemetry.interpret(row)["mcp_repeats"])

    def test_versioned_and_older_rows_keep_all_repeats(self):
        row = telemetry.from_usage(
            dict(USAGE, repeated_calls=1, repeated_successful_calls=0)
        )
        self.assertEqual(1, telemetry.interpret(row)["mcp_repeats"])
        old = telemetry.interpret({"mcp_calls": 3, "mcp_repeats": 2})
        self.assertEqual(2, old["mcp_repeats"])
        self.assertIsNone(old["mcp_repeat_failures"])


if __name__ == "__main__":
    unittest.main()
