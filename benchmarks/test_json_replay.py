import json
import unittest
from pathlib import Path

import json_replay


class JSONReplayTests(unittest.TestCase):
    def test_totals_use_token_weights_and_keep_losses(self):
        def row(size):
            return {
                "full_result": size,
                "jq_result": 3,
                "separate_results": 6,
                "combined_result": 5,
                "separate_exchanges": 30,
                "combined_exchange": 20,
            }

        data = json_replay.report([row(1), row(99)])
        results = data["comparisons"]
        full = results["combined_result_vs_full_result"]
        self.assertEqual(full["saved_percent"], 90)
        self.assertEqual(full["saved_90"], 1)
        self.assertEqual(full["smaller"], 1)
        self.assertLess(results["combined_result_vs_jq_result"]["saved_percent"], 0)
        with self.assertRaises(ValueError):
            json_replay.report([])

    def test_same_corpus_as_manifest_questions(self):
        directory = Path(__file__).parent
        data = json.loads((directory / "json-replay.json").read_text())
        old = json.loads((directory / "lookup-results.json").read_text())[
            "json-compact"
        ]
        self.assertEqual(data["corpus"], old["corpus"])
        self.assertEqual(data["verified"], old["questions"])
        for name, result in data["comparisons"].items():
            after, before = name.split("_vs_")
            totals = data["tokens"]
            saved = 100 * (1 - totals[after] / totals[before])
            self.assertEqual(result["saved_percent"], round(saved, 2))
            self.assertLessEqual(result["saved_90"], result["smaller"])
            self.assertLessEqual(result["smaller"], data["verified"])
