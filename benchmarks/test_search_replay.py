import json
import unittest
from pathlib import Path

import search_replay as search


class SearchReplay(unittest.TestCase):
    def test_reconstruct(self):
        self.assertEqual(
            search.expand(search.HEADER + "a.go\n1,2: x:y\nb.go\n8:\n"),
            "a.go:1: x:y\na.go:2: x:y\nb.go:8:\n",
        )
        for bad in (
            "1:bad\n",
            "a.go\n2,1,:x\n",
            "a.go\n",
            "a.go\n1-3:x\n",
            "a.go\n1:x\nb.go\n",
        ):
            with self.assertRaises(ValueError):
                search.expand(search.HEADER + bad)

    def test_totals(self):
        data = json.loads(Path(__file__).with_name("search-replay.json").read_text())
        rows = data["rows"]
        self.assertEqual(len({(r["path"], r["pattern"]) for r in rows}), 48)
        for key in ("rg", "previous", "heading"):
            self.assertEqual(data["totals"][key], search.summary(rows, key))
        for label in ("pilot", "additional"):
            group = [r for r in rows if r["set"] == label]
            self.assertEqual(len(group), 24)
            self.assertEqual(data["sets"][label], search.summary(group, "rg"))
        self.assertGreater(data["totals"]["heading"]["larger"], 0)
