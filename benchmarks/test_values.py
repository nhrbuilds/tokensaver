import json
import unittest
from pathlib import Path

import values_replay as replay
import values_sessions as live


def read(name):
    return json.loads(Path(__file__).with_name(name + ".json").read_text())


class SettingsTests(unittest.TestCase):
    def test_order_and_types(self):
        for raw in ("[1]", "[false]", '["0",1]', "null"):
            with self.assertRaises(ValueError):
                replay.verify(raw, [0])
        replay.verify('[false,1,"2",null]', [False, 1, "2", None])
        doc = "params: [123, '123', false, null, 'null']"
        for i, expected in enumerate([123, "123", False, None, "null"]):
            actual = replay.yaml_expected(doc, ("params", i))
            self.assertEqual(actual, expected)
            self.assertIs(type(actual), type(expected))

    def test_same_corpus(self):
        old = read("manifest-replay")
        data = read("values-replay")
        triples = data.pop("triples")
        self.assertEqual(old.keys(), data.keys())
        for kind, row in data.items():
            for name in ("files", "baseline", "corpus"):
                self.assertEqual(row[name], old[kind][name])
            self.assertEqual(row["brief"], old[kind]["prepared"])
        for row in [*data.values(), triples]:
            self.assertEqual(row["files"], row["verified"] + row["refused"])
            self.assertEqual(
                row["saved"], round(100 * (1 - row["prepared"] / row["baseline"]), 2)
            )
            self.assertLessEqual(row["reached_90"], row["smaller"])
            self.assertLessEqual(row["smaller"], row["verified"])
        self.assertEqual(triples["scalars_verified"], 3 * triples["verified"])
        self.assertEqual(sum(row["prepared"] for row in data.values()), 18157)

    def test_sessions(self):
        trials = read("values-sessions")
        rows = trials["trials"]
        self.assertEqual(list(live.schedule()), [(r["agent"], r["mode"]) for r in rows])
        self.assertEqual(len({r["fixture"] for r in rows}), 1)
        for r in [*rows, *trials["diagnostics"]]:
            self.assertEqual(r["total"], r["input"] + r["output"])
            self.assertGreaterEqual(r["input"], r["cache_read"])
        for mode in live.MODES:
            pair = [r for r in rows if r["mode"] == mode]
            if mode in ("focus", "compare"):
                for r in pair:
                    self.assertEqual(
                        (r["local_calls"], r["values_calls"], r["errors"]), (1, 1, 0)
                    )
            if mode in ("review", "compare"):
                self.assertTrue(all(r["passed"] for r in pair))
        self.assertEqual(sum(r["total"] for r in rows if r["mode"] == "review"), 6855)
        self.assertEqual(sum(r["total"] for r in rows if r["mode"] == "direct"), 30809)
        self.assertEqual(sum(r["passed"] for r in rows if r["mode"] == "direct"), 1)
