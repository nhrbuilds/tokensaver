"""Tests for the whole-session accounting module. Offline, no models."""

import json
import unittest
from pathlib import Path

import session_cost

ROOT = Path(__file__).resolve().parent

CODEX_ROW = {
    "input": 1000,
    "cache_read": 600,
    "cache_write": 100,
    "output": 200,
    "reasoning": 80,
    "total": 1200,
    "failed_tools": ["a", "b"],
    "repeats": 3,
}
OPENCODE_ROW = {
    "input_including_cache": 1000,
    "input_uncached": 400,
    "output": 200,
    "reasoning": 80,
    "mcp_errors": 4,
    "mcp_repeats": 1,
}


class SessionCostTests(unittest.TestCase):
    def test_codex_reasoning_is_not_double_counted(self):
        part = session_cost.complete(CODEX_ROW)
        self.assertEqual(part["shape"], "codex")
        self.assertTrue(part["reasoning_in_output"])
        self.assertEqual(part["cached_input"], 600)
        self.assertEqual(part["uncached_input"], 400)
        self.assertEqual(part["reasoning"], 80)
        # total is input + output; the 80 reasoning tokens are already inside output.
        self.assertEqual(part["total"], 1200)
        self.assertEqual(part["total"], part["cached_input"] + part["uncached_input"] + part["output"])
        self.assertEqual(part["failed_attempts"], 2)
        self.assertEqual(part["repeated_attempts"], 3)

    def test_opencode_reasoning_is_added_once(self):
        part = session_cost.complete(OPENCODE_ROW)
        self.assertEqual(part["shape"], "opencode")
        self.assertFalse(part["reasoning_in_output"])
        self.assertEqual(part["cached_input"], 600)
        self.assertEqual(part["uncached_input"], 400)
        self.assertEqual(part["total"], 1000 + 200 + 80)
        self.assertEqual(part["failed_attempts"], 4)
        self.assertEqual(part["repeated_attempts"], 1)
        # Adding reasoning twice would be 1360; the complete session is 1280.
        self.assertNotEqual(part["total"], part["total"] + part["reasoning"])

    def test_reasoning_none_is_zero(self):
        row = dict(CODEX_ROW, reasoning=None)
        self.assertEqual(session_cost.complete(row)["reasoning"], 0)
        self.assertEqual(session_cost.session_total(row), 1200)

    def test_summarize_splits_cached_and_uncached(self):
        totals = session_cost.summarize([CODEX_ROW, OPENCODE_ROW])
        self.assertEqual(totals["sessions"], 2)
        self.assertEqual(totals["cached_input"], 1200)
        self.assertEqual(totals["uncached_input"], 800)
        self.assertEqual(totals["output"], 400)
        self.assertEqual(totals["reasoning"], 160)
        self.assertEqual(totals["total"], 1200 + 1280)
        self.assertEqual(totals["failed_attempts"], 6)
        self.assertEqual(totals["repeated_attempts"], 4)

    def test_invalid_rows_are_rejected(self):
        bad = [
            dict(CODEX_ROW, total=1201),
            dict(CODEX_ROW, cache_read=1001),
            dict(CODEX_ROW, reasoning=201),
            dict(CODEX_ROW, output=-1),
            dict(CODEX_ROW, output=True),
            dict(OPENCODE_ROW, input_uncached=1001),
            dict(OPENCODE_ROW, reasoning=-1),
            {"something": "else"},
            dict(CODEX_ROW, **OPENCODE_ROW),
        ]
        for row in bad:
            with self.subTest(row=row), self.assertRaises(ValueError):
                session_cost.complete(row)

    def test_recorded_studies_compute(self):
        # Every recorded row of both shapes must produce a complete breakdown.
        workflows = json.loads((ROOT / "workflows.json").read_text())
        codex_rows = [row for rows in workflows.values() for row in rows if isinstance(row, dict) and "total" in row]
        self.assertGreater(len(codex_rows), 0)
        for row in codex_rows:
            part = session_cost.complete(row)
            self.assertEqual(part["shape"], "codex")
            self.assertEqual(part["total"], row["total"])
        study = json.loads((ROOT / "opencode-subq-study.json").read_text())
        opencode_rows = study["rows"]
        self.assertGreater(len(opencode_rows), 0)
        for row in opencode_rows:
            part = session_cost.complete(row)
            self.assertEqual(part["shape"], "opencode")
            self.assertEqual(
                part["total"],
                row["input_including_cache"] + row["output"] + row["reasoning"],
            )


if __name__ == "__main__":
    unittest.main()
