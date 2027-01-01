import json
import unittest

import review_groups


class ReviewGroupTests(unittest.TestCase):
    def test_accounting(self):
        data = review_groups.recorded()
        result = review_groups.report(data)
        self.assertEqual(result["keys"]["regressions"], 2)
        self.assertEqual(result["single"]["regressions"], 7)
        self.assertEqual(result["multiple"]["correct"], [27, 29])
        self.assertEqual(result["multiple"]["regressions"], 1)
        self.assertEqual(result["wide"]["correct"], [21, 24])
        self.assertEqual(result["wide"]["saved"], 89.01)
        self.assertEqual(result["wide"]["excluding_cache"], 61.02)
        self.assertEqual(result["wide"]["reached_90"], 1)
        self.assertEqual(result["wide"]["regressions"], 0)
        for rows in data.values():
            for row in rows:
                self.assertFalse({"answer", "quotes", "prompt"} & row.keys())

    def test_missing_or_unmatched(self):
        for key in ("keys", "single", "multiple", "wide"):
            for field, value in (
                ("total", 0),
                ("fixture", "wrong"),
                ("passed", [True]),
                ("output", True),
            ):
                data = review_groups.recorded()
                data[key][0][field] = value
                with self.assertRaises(ValueError):
                    review_groups.report(data)
            data = review_groups.recorded()
            data[key].pop()
            with self.assertRaises(ValueError):
                review_groups.report(data)

    def test_grading_uses_only_answers(self):
        item = {"answer": "wrong", "quotes": ["right"]}
        self.assertEqual(
            json.loads(review_groups.decode_review(json.dumps([item]), 1)), ["wrong"]
        )
        for items in (
            [],
            [item, item],
            ["string"],
            [dict(item, quotes=[])],
            [dict(item, quotes=[" "])],
        ):
            with self.assertRaises(ValueError):
                review_groups.decode_review(json.dumps(items), 1)
