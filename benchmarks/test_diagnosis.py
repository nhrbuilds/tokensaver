import json
import unittest
from pathlib import Path

import diagnosis
import repairs


class DiagnosisTests(unittest.TestCase):
    def test_exact_answers(self):
        expected = "if value >= max:\nif value > max:"
        self.assertTrue(
            diagnosis.grade("  if value >= max:\n  if value > max:", expected)
        )
        self.assertFalse(diagnosis.grade(expected + "\nextra", expected))
        self.assertFalse(diagnosis.grade(expected.splitlines()[-1], expected))
        self.assertFalse(diagnosis.grade("a b c e d", "a b c d e"))

    def test_recorded_pairs(self):
        rows = json.loads(Path(diagnosis.__file__).with_suffix(".json").read_text())
        self.assertEqual(len(rows), 2 * len(diagnosis.SCHEDULE))
        for case, agent, first in diagnosis.SCHEDULE:
            pair = [row for row in rows if row["case"] == case]
            self.assertEqual([r["enabled"] for r in pair], [first, not first])
            self.assertTrue(pair[0]["fixture"])
            self.assertEqual(pair[0]["fixture"], pair[1]["fixture"])
            for row in pair:
                self.assertEqual(row["agent"], agent)
                self.assertEqual(row["model"], repairs.MODELS[agent])
                self.assertIs(type(row["passed"]), bool)
                self.assertGreater(row["input"], 0)
                self.assertGreaterEqual(row["output"], 0)
                self.assertLessEqual(row["cache_read"], row["input"])
                self.assertEqual(row["input"] + row["output"], row["total"])
                self.assertNotIn("answer", row)
