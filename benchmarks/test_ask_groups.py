import json
import unittest
from pathlib import Path

import ask_groups
import repairs


class AskGroupsTests(unittest.TestCase):
    def setUp(self):
        self.rows = json.loads(Path(__file__).with_name("ask-groups.json").read_text())

    def test_mixed_units(self):
        result = ask_groups.summary(self.rows)
        self.assertEqual(result["claude"]["unit"], "tokens")
        self.assertEqual(result["claude"]["saved_percent"], 87.27)
        self.assertEqual(result["kimi-k3"]["unit"], "credits")
        self.assertEqual(result["grok-4.7"]["passed"], [0, 4])
        for row in self.rows:
            self.assertNotIn("answer", row)
            if row["mode"] == "ask":
                self.assertEqual(row["status"], 0)
                self.assertEqual(row["calls"], 0)
                self.assertTrue(all(row["passed"]))

    def test_unmatched_sessions(self):
        with self.assertRaises(ValueError):
            ask_groups.summary(self.rows[:-1])
        self.rows[0]["fixture"] = "other"
        with self.assertRaises(ValueError):
            ask_groups.summary(self.rows)

    def test_reader_rules(self):
        script = (repairs.REPO / "internal" / "cli" / "standalone.sh").read_text()
        self.assertIn("rules='" + repairs.READER_PROMPT + "'", script)
