import json
import unittest
from pathlib import Path

import holdout
import holdout_suite

RECORD = Path(__file__).with_name("holdout-suite.json")


class HoldoutSuiteTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.record = json.loads(RECORD.read_text())
        cls.cases = list(holdout_suite.cases())

    def test_has_the_layer_b_minimum(self):
        self.assertGreaterEqual(len(self.cases), 100)
        self.assertGreaterEqual(len({c["family"] for c in self.cases}), 20)

    def test_workloads_are_distinct(self):
        names = [c["name"] for c in self.cases]
        self.assertEqual(len(names), len(set(names)))
        pairs = [(tuple(c["argv"]), c["raw"]) for c in self.cases]
        self.assertEqual(len(pairs), len(set(pairs)))

    def test_includes_small_successful_and_failing_workloads(self):
        self.assertTrue([c for c in self.cases if len(c["raw"]) < 300])
        self.assertTrue([c for c in self.cases if c["exit"] == 0])
        self.assertTrue([c for c in self.cases if c["exit"] != 0])

    def test_facts_hold_in_their_raw_text(self):
        for case in self.cases:
            with self.subTest(case["name"]):
                raw = holdout.baseline(case)
                self.assertEqual([], holdout.missing(raw, case["facts"]))

    def test_recorded_facts_have_not_changed(self):
        now = {c["name"]: holdout.facts_digest(c["facts"]) for c in self.cases}
        self.assertEqual(
            {r["name"]: r["facts_sha256"] for r in self.record["rows"]}, now
        )

    def test_recorded_workloads_lost_no_facts(self):
        self.assertEqual(0, self.record["totals"]["cases_with_lost_facts"])
        self.assertEqual([], [r["name"] for r in self.record["rows"] if r["lost"]])
        self.assertEqual(len(self.cases), len(self.record["rows"]))


if __name__ == "__main__":
    unittest.main()
