import unittest

import evidence_sessions as evidence
import reader_audit


class EvidenceTests(unittest.TestCase):
    def setUp(self):
        self.rows = reader_audit.read("evidence-sessions")

    def test_paired_totals(self):
        report = evidence.report(self.rows)
        old, new = report["earlier"], report["repeat"]
        self.assertEqual(old["tokens"], [149676, 31920])
        self.assertEqual(new["tokens"], [149676, 28174])
        self.assertEqual(new["excluding_cache_reads"], [53296, 23950])
        self.assertEqual(old["passed"], [6, 3])
        self.assertEqual(new["passed"], [6, 7])
        self.assertEqual(new["regressions"], 1)
        self.assertEqual(new["passed_and_saved_90"], 3)
        self.assertEqual(
            [(row["agent"], row["case"]) for row in self.rows if not row["passed"]],
            [("codex", "reader.go")],
        )

    def test_no_unmatched_results(self):
        for bad in [
            self.rows[:-1],
            [*self.rows, self.rows[0]],
            *[
                [dict(self.rows[0], **change), *self.rows[1:]]
                for change in [
                    {"fixture": "different"},
                    {"evidence_sha256": "different"},
                    {"cache_read": -1},
                    {"model": "other"},
                    {"effort": "other"},
                    {"total": 0},
                    {"passed": 1},
                    {"prepared": False},
                ]
            ],
        ]:
            with self.assertRaises(ValueError):
                evidence.report(bad)
