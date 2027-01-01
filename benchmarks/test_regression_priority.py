import hashlib
import json
import unittest
from pathlib import Path

import regression_priority as priority

ROOT = Path(__file__).resolve().parent
MANIFEST = ROOT / "regressions" / "manifest.json"
PRIORITY = ROOT / "regressions" / "PRIORITY.md"


class RegressionPriorityTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.before = hashlib.sha256(MANIFEST.read_bytes()).hexdigest()
        cls.manifest = json.loads(MANIFEST.read_text())
        cls.rows = priority.prioritized()

    def test_report_does_not_modify_the_frozen_manifest(self):
        self.assertEqual(30, len(self.rows))
        self.assertEqual(32, len(self.manifest["entries"]))
        self.assertEqual(
            self.before, hashlib.sha256(MANIFEST.read_bytes()).hexdigest()
        )

    def test_lists_every_open_record_once_and_no_fixed_record(self):
        open_ids = {
            entry["id"]
            for entry in self.manifest["entries"]
            if entry["status"] != "fixed"
        }
        self.assertEqual(open_ids, {entry["id"] for entry in self.rows})
        self.assertEqual(len(self.rows), len(open_ids))
        for entry in self.rows:
            self.assertNotEqual("fixed", entry["status"])
            self.assertEqual("documented" if entry["status"] == "documented" else "evidence-incomplete", entry["status"])

    def test_priority_order_follows_missing_evidence_reasoning_ambiguity_formatting(self):
        tiers = [priority.tier(entry)[0] for entry in self.rows]
        self.assertEqual(sorted(tiers), tiers)
        self.assertEqual(13, tiers.count(0))
        self.assertIn(1, tiers)
        self.assertIn(2, tiers)
        self.assertIn(3, tiers)
        self.assertEqual(len(self.rows), sum(tiers.count(n) for n in range(5)))

    def test_retry_records_come_before_other_records_in_the_same_tier(self):
        for tier_value in range(5):
            same = [entry for entry in self.rows if priority.tier(entry)[0] == tier_value]
            flags = [priority.retry_related(entry) for entry in same]
            if True in flags:
                first_false = flags.index(False) if False in flags else len(flags)
                self.assertFalse(flags[first_false:].count(True))

    def test_checked_in_report_is_current(self):
        self.assertEqual(priority.report(), PRIORITY.read_text())


if __name__ == "__main__":
    unittest.main()
