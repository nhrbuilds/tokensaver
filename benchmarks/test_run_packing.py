import json
import unittest
from pathlib import Path

import answer_groups
import measure
import pack_replay


class ConsoleStudy(unittest.TestCase):
    def test_independent_table_parser(self):
        text = (
            "before\n[rows 6, substitute columns left to right]\njob ⟨1⟩=⟨2⟩\n"
            + "00a waiting\n2ab done\n" * 3
            + "[repeat 4 × 1 lines]\nafter\n"
        )
        self.assertEqual(
            list(measure.expand(text, tables=True)),
            ["before"] + ["job 00a=waiting", "job 2ab=done"] * 3 + ["after"] * 4,
        )
        with self.assertRaises(ValueError):
            list(measure.expand(text.replace("00a waiting", "00a"), tables=True))

    def test_run_results(self):
        data = json.loads(Path(__file__).with_name("run-packing.json").read_text())
        rows = data["cases"]
        self.assertEqual(
            {r["file"] for r in rows}, {file for file, _ in pack_replay.captures()}
        )
        self.assertEqual(len(rows), 27)
        for r in rows:
            self.assertLessEqual(r["opt_in"], r["default"])
            self.assertEqual(r["packed"], r["opt_in"] < r["default"])
        for key, source, target in [
            ("default", "raw", "default"),
            ("opt_in", "raw", "opt_in"),
            ("increment", "default", "opt_in"),
        ]:
            self.assertEqual(
                data[key],
                pack_replay.score([r[source] for r in rows], [r[target] for r in rows]),
            )


class AnswerStudy(unittest.TestCase):
    def test_mistakes_count(self):
        results = answer_groups.report(answer_groups.recorded())
        self.assertEqual(results["codex"]["initial"]["passed"], [27, 27])
        self.assertEqual(results["codex"]["initial"]["regressions"], 3)
        self.assertEqual(results["claude"]["initial"]["rejected"], 1)
        self.assertEqual(results["claude"]["revised"]["passed"], [24, 29])
        self.assertEqual(results["claude"]["revised"]["regressions"], 1)
        for result in results.values():
            self.assertEqual(result["evidence"]["questions"], 14)
            self.assertEqual(result["initial"]["questions"], 30)

    def test_mismatched_runs(self):
        for change in ({"fixture": "other"}, {"effort": "other"}, {"input": 0}):
            data = answer_groups.recorded()
            data["initial"][0].update(change)
            with self.assertRaises(ValueError):
                answer_groups.report(data)
        data = answer_groups.recorded()
        data["initial"].pop()
        with self.assertRaises(ValueError):
            answer_groups.report(data)

    def test_pair_format(self):
        self.assertEqual(
            answer_groups.evidence_answers('[["test","result"],null]', 2),
            '["result", null]',
        )
        for value in ["[]", '[["test",""]]', '[["result"]]', '[["proof",2]]']:
            self.assertEqual(answer_groups.evidence_answers(value, 1), "[]")
