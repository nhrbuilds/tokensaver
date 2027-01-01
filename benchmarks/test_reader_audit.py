"""Tests for pairing and accounting of historic read-only trials."""

import unittest

import reader_audit as audit


class ReaderAuditTests(unittest.TestCase):
    def test_historical_totals(self):
        results = audit.report()
        all_rows = results["all"]
        previous = audit.score(
            [
                pair
                for label, pairs in audit.samples().items()
                if label != "inventory"
                for pair in pairs
            ]
        )
        self.assertEqual(previous["pairs"], 34)
        self.assertEqual(previous["tokens"], [590955, 130005])
        self.assertEqual(results["studies"]["inventory"]["regressions"], 1)
        self.assertEqual(all_rows["pairs"], 36)
        self.assertEqual(all_rows["passed"], [32, 30])
        self.assertEqual(all_rows["regressions"], 4)
        self.assertEqual(all_rows["tokens"], [652432, 136731])
        self.assertEqual(all_rows["excluding_cache_reads"], [237400, 115611])
        self.assertEqual(all_rows["if_failed_answers_retried"], 274082)
        for groups in ("studies", "clients"):
            for field in (
                "regressions",
                "pairs",
                "passed_and_saved_90",
                "passed_and_smaller_excluding_cache_reads",
            ):
                self.assertEqual(
                    all_rows[field], sum(r[field] for r in results[groups].values())
                )

    def test_not_interchangeable(self):
        a, b = audit.samples()["settings"][0]
        for changed in [
            dict(b, model="other"),
            dict(b, fixture="different"),
            dict(b, prepared=False),
            dict(b, cache_read=-5),
        ]:
            with self.assertRaises(ValueError):
                audit.direct([a, changed], 1)
        with self.assertRaises(ValueError):
            audit.direct([a, b, b], 1)

    def test_quality_and_cache_accounting(self):
        a, b = audit.samples()["settings"][0]
        base = dict(a, input=100, cache_read=90, total=100, output=0, passed=True)
        small = dict(b, input=10, cache_read=0, total=10, output=0, passed=False)
        r = audit.score([(base, small)])
        self.assertEqual(r["saved_at_least_90"], 1)
        self.assertEqual(r["passed_and_saved_90"], 0)
        self.assertEqual(r["saved_percent_excluding_cache_reads"], 0)
        self.assertEqual(r["saved_percent_if_retried"], -10)
