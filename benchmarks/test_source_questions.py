import json
import unittest
from pathlib import Path

import source_questions
import stdlib_questions


class SourceQuestions(unittest.TestCase):
    def test_reject_mutations(self):
        raw = b"func pay() {\n    send()\n}\n\npay()\npay()\n"
        spans = [(0, raw.index(b"}") + 1)]
        draft = "~~~L1-3\nfunc pay() {\n    send()\n}\n@@L5-6\npay()\npay()\n~~~\n"
        source_questions.check(raw, "pay", spans, draft)
        for changed in (
            draft.replace("send", "skip"),
            draft.replace("@@L5-6", "@@L4-5"),
            draft.replace("pay()\npay()", "pay()"),
            draft.replace("~~~\n", ""),
            "~~~L1-1\nfunc pay() {\n@@L5-6\npay()\npay()\n~~~\n",
        ):
            with self.assertRaises(ValueError):
                source_questions.check(raw, "pay", spans, changed)

    def test_paired_cli_results(self):
        rows = json.loads(
            Path(stdlib_questions.__file__).with_suffix(".json").read_text()
        )
        self.assertEqual(len(rows), 2 * len(stdlib_questions.CASES))
        pairs = {(r["case"], r["enabled"]): r for r in rows}
        for index, (agent, *_) in enumerate(stdlib_questions.CASES):
            control, brief = pairs[index, False], pairs[index, True]
            for key in ("fixture", "agent", "effort", "model"):
                self.assertEqual(control[key], brief[key])
            self.assertEqual(brief["agent"], agent)
            self.assertTrue(brief["prepared"])
            self.assertFalse(control["prepared"])
            for row in (control, brief):
                self.assertTrue(row["passed"])
                self.assertEqual(row["input"] + row["output"], row["total"])
            self.assertLess(brief["total"], control["total"])
        self.assertEqual(
            [
                sum(r["total"] for r in rows if r["enabled"] == on)
                for on in (False, True)
            ],
            [125810, 55601],
        )
