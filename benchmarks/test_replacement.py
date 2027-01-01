import json
import unittest
from pathlib import Path

import replacement_sessions as sessions


class TestReplacement(unittest.TestCase):
    def test_recorded(self):
        report = sessions.summary(sessions.recorded())
        self.assertEqual(report["codex_medium"]["passed"], [2, 3])
        self.assertEqual(report["codex_low"]["regressions"], 3)
        self.assertEqual(report["claude_low"]["passed_with_90"], 3)
        self.assertEqual(report["kimi-k3"]["credits"][2], 12.93)
        self.assertEqual(report["grok-4.7"]["passed_with_savings"], 1)
        for field, result in [
            ("total", [186804, 21251]),
            ("excluding_cache", [37331, 8579]),
        ]:
            self.assertEqual(
                [
                    a + b
                    for a, b in zip(
                        report["codex_medium"][field][:2],
                        report["claude_low"][field][:2],
                    )
                ],
                result,
            )

    def test_mismatches(self):
        for change in ({"effort": "low"}, {"fixture": "different"}, {"total": 0}):
            rows = sessions.recorded()
            row = next(r for r in rows["matched"] if r["client"] == "codex")
            row.update(change)
            with self.assertRaises(ValueError):
                sessions.summary(rows)
        rows = sessions.recorded()
        rows["matched"].pop()
        with self.assertRaises(ValueError):
            sessions.summary(rows)

    def test_longer_identifiers_preserved(self):
        _, _, api = sessions.fixture("api")
        self.assertIn("min_item_cost", api["fields.sql"])
        self.assertIn("unit_price", api["fields.sql"])
        self.assertIn("item_cost_net", api["export.py"])
        self.assertIn("# backoff_ms", sessions.fixture("settings")[2]["sample.toml"])

    def test_replay(self):
        data = json.loads(
            Path(__file__).with_name("replacement-replay.json").read_text()
        )
        self.assertEqual(data["cases"], 1937)
        self.assertEqual(data["direct_pass"], data["uniform_pass"])
        self.assertEqual(data["uniform_pass"] + data["neither"], data["cases"])
        self.assertEqual(data["less"], data["line_pass"])
        self.assertEqual(
            round(
                100 * (1 - data["uniform_tokens_with_fallback"] / data["line_tokens"]),
                2,
            ),
            data["saved_percent"],
        )
