"""Validate recorded edit comparisons without launching an agent."""

import json
import tempfile
import unittest
from pathlib import Path

import function_edits as fe
import function_selection as fs


class FunctionEdits(unittest.TestCase):
    def test_recorded_sessions(self):
        rows = json.loads(Path(__file__).with_name("function-edits.json").read_text())
        expected = {}
        for case in fe.edits.CASES:
            with tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                guard = fe.fixture(case, root)
                self.assertTrue(fe.intact(root, case, guard))
                expected[case.name] = (fe.repairs.digest(root), case.agent)
                target = root / case.edits[0].filename
                target.write_bytes(b" " + target.read_bytes())
                self.assertFalse(fe.intact(root, case, guard))
        for arm in ("reference", "initial", "native", "revised", "initial_repeat"):
            self.assertCountEqual(
                [row["case"] for row in rows[arm]],
                ["retry"] if arm == "initial_repeat" else expected.keys(),
            )
            for row in rows[arm]:
                self.assertEqual((row["fixture"], row["agent"]), expected[row["case"]])
                self.assertEqual(row["model"], fe.repairs.MODELS[row["agent"]])
                self.assertEqual(row["prepared"], arm != "native")
                self.assertTrue(row["unchanged_outside"])
                self.assertEqual(
                    row["passed"],
                    not (arm.startswith("initial") and row["case"] == "retry"),
                )
                self.assertEqual(
                    row["applied"], arm != "initial" or row["case"] != "retry"
                )
                if arm == "reference":
                    self.assertLessEqual(10 * row["selected"], row["full"])
                else:
                    self.assertEqual(row["input"] + row["output"], row["total"])
                    self.assertTrue(0 <= row["cache_read"] <= row["input"])
        self.assertEqual(
            [
                sum(r["total"] for r in rows[k])
                for k in ("native", "initial", "initial_repeat", "revised")
            ],
            [123845, 15365, 1784, 15438],
        )
        for ref, actual in zip(rows["reference"], rows["revised"], strict=True):
            self.assertEqual(
                (ref["case"], ref["prompt_bytes"]),
                (actual["case"], actual["prompt_bytes"]),
            )

    def test_usage(self):
        log = "claude reported 14 tokens (9 input including 3 cache reads, 5 output)\n"
        self.assertEqual(fe.usage_from_send("claude", log)["cache_read"], 3)
        for broken in (
            "",
            log + log,
            log.replace("14", "13"),
            log.replace("3 cache", "10 cache"),
        ):
            with self.assertRaises(ValueError):
                fe.usage_from_send("claude", broken)

    def test_exact_numbered_source(self):
        pair = (("a.py", "f"), ("b.py", "g"))
        data = {"a.py": "def f(): pass\n# end\n", "b.py": "\ndef g(): pass\n"}
        spans = {pair[0]: [(1, "def f(): pass")], pair[1]: [(2, "def g(): pass")]}
        prompt = 'Target 1 "a.py"\nLines 1-1\n1|def f(): pass\nTarget 2 "b.py"\nLines 2-2\n2|def g(): pass\n'
        self.assertTrue(fs.complete(prompt, pair, data, spans))
        for bad in (
            prompt.replace("1-1", "1-2"),
            prompt.replace("1|", "2|"),
            prompt.replace("b.py", "a.py"),
            prompt.replace("2|def g(): pass", ""),
            prompt.replace("pass", "fail"),
            prompt.replace("Target 2", "2|# end\nTarget 2"),
        ):
            self.assertFalse(fs.complete(bad, pair, data, spans))
