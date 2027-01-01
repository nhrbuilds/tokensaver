import json
import unittest
from pathlib import Path

import holdout
import holdout_unseen

RECORD = Path(__file__).with_name("holdout-unseen.json")


class UnseenHoldoutTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.record = json.loads(RECORD.read_text())
        cls.cases = list(holdout_unseen.cases())

    def test_fresh_families_are_present_and_independent(self):
        families = {c["family"] for c in self.cases}
        self.assertEqual({"bug-diagnosis", "multi-file-change", "infrastructure"}, families)
        self.assertGreaterEqual(len(self.cases), 12)
        pairs = [(tuple(c["argv"]), c["raw"]) for c in self.cases]
        self.assertEqual(len(pairs), len(set(pairs)))

    def test_facts_hold_in_raw_text(self):
        for case in self.cases:
            with self.subTest(case["name"]):
                self.assertEqual([], holdout.missing(holdout.baseline(case), case["facts"]))

    def test_recorded_workloads_lost_no_facts(self):
        self.assertEqual(0, self.record["totals"]["cases_with_lost_facts"])
        self.assertEqual([], [r["name"] for r in self.record["rows"] if r["lost"]])
        now = {c["name"]: holdout.facts_digest(c["facts"]) for c in self.cases}
        self.assertEqual(
            {r["name"]: r["facts_sha256"] for r in self.record["rows"]}, now
        )


if __name__ == "__main__":
    unittest.main()
