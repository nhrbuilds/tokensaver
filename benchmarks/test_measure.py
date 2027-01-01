import tempfile
import unittest
from itertools import product
from pathlib import Path

import compare
import measure
import sessions


class EvidenceTests(unittest.TestCase):
    def test_manifest(self):
        self.assertEqual(len(list(measure.cases("all"))), 48)

    def test_mutations(self):
        raw = "app.ts(1,2): error TS123: foo\napp.ts(2,2): error TS123: foo"
        span = "  app.ts(1-2): error TS123: foo  (×2) [col 2]"
        self.assertTrue(measure.preserves("compiler", raw, span))
        for part in ["app.ts", "TS123", "foo", "col 2"]:
            self.assertFalse(
                measure.preserves("compiler", raw, span.replace(part, part + "1"))
            )
        with self.assertRaises(ValueError):
            measure.preserves("compiler", raw, span.replace("×2", "×3"))

    def test_expand(self):
        original = "+v08;v09;v10;v11;"
        template = "+[repeat 4 fragments joined, ranges +1 together]\nv⟨08..11⟩;"
        self.assertTrue(measure.preserves("diff", original, template))
        self.assertFalse(measure.preserves("diff", original + "\n-b", template))
        with self.assertRaises(ValueError):
            list(measure.expand(template.replace("11", "12")))

    def test_grader(self):
        with tempfile.TemporaryDirectory() as tmp:
            for i, (_, bug, _, expected) in enumerate(sessions.EDITS):
                _, check, exact = sessions.task(Path(tmp), i)
                proposed = (
                    chr(96) * 3 + "python\nreturn " + expected + "\n" + chr(96) * 3
                )
                self.assertTrue(check(proposed))
                self.assertFalse(exact(proposed))
                self.assertFalse(check("return " + bug))
            _, check, exact = sessions.task(Path(tmp), 6)
            self.assertTrue(check("store.go:27:3 error undefined: invalid reference"))
            self.assertFalse(exact("store.go:27:3 error undefined: invalid reference"))
            self.assertFalse(check("store.go:27:1 undefined"))

    def test_project_workflows(self):
        answers = [
            "409 guest",
            "422 empty",
            "submit retry",
            "accept close",
            "212 se",
            "53 se",
            "retry 15",
            "pause 15",
            "return price * count + fee",
            "return (price - fee) * count",
            "dark 9",
            "light 6",
        ]
        self.assertEqual(len(sessions.TASKS), 12 + len(answers))
        for i, answer in enumerate(answers, start=12):
            with self.subTest(task=i), tempfile.TemporaryDirectory() as tmp:
                _, check, exact = sessions.task(Path(tmp), i)
                self.assertTrue(check(answer))
                self.assertTrue(exact(answer))
                self.assertFalse(check("wrong answer"))

    def test_offline_report(self):
        rows = [
            {
                "name": c["name"],
                "split": c["split"],
                "encoding": encoding,
                "verified": True,
                "original": 4000,
                "returned": 400,
            }
            for c in measure.cases("all")
            for encoding in measure.ENCODINGS
        ]
        self.assertTrue(compare.offline_pass(rows))
        for missing in ("development", "validation"):
            self.assertFalse(
                compare.offline_pass([r for r in rows if r["split"] != missing])
            )
        for invalid in (
            rows[1],
            dict(rows[0], verified=False),
            dict(rows[0], original=0),
            dict(rows[0], returned=-1),
            dict(rows[0], returned=True),
        ):
            self.assertFalse(compare.offline_pass([invalid, *rows[1:]]))

    def test_gate(self):
        self.assertFalse(compare.offline_pass([]))
        rows = [
            dict(
                zip(compare.KEY, key),
                **dict.fromkeys(compare.METRICS[:-2], 1),
                family=sessions.FAMILIES[key[1]],
                seconds=1,
                reported_cost=0,
                passed=True,
                format_ok=True,
                used_mcp=key[-1],
                mcp_calls=int(key[-1]),
                mcp_errors=0,
            )
            for key in product(sessions.MODELS, sessions.TASKS, range(3), (False, True))
        ]
        self.assertFalse(compare.compare(rows[:-1])["quality_pass"])
        equal = compare.compare(rows)
        self.assertTrue(equal["quality_pass"])
        self.assertFalse(equal["coverage_pass"])
        self.assertFalse(equal["overall_pass"])
        self.assertLess(equal["maximum_reduction_with_same_first_inputs"], 0.90)
        for r in rows:
            if not r["enabled"]:
                r["input_including_cache"] = 28
        winning = compare.compare(rows)
        self.assertTrue(winning["coverage_pass"])
        self.assertTrue(winning["overall_pass"])
        for field in (
            {"reported_cost": 1},
            {"seconds": float("inf")},
            {"reported_cost": False},
        ):
            self.assertFalse(
                compare.compare([dict(rows[0], **field), *rows[1:]])["complete"]
            )
        for field in (
            {"enabled": 0},
            {"task": False},
            {"family": "other"},
            {"mode": "preload"},
        ):
            with self.assertRaises(ValueError):
                compare.compare([dict(rows[0], **field), *rows[1:]])
        for r in rows:
            if r["enabled"] and sessions.FAMILIES[r["task"]] in ("small-file", "docs"):
                r["used_mcp"] = False
                r["mcp_calls"] = 0
        self.assertFalse(compare.compare(rows)["coverage_pass"])
        rows[-1]["reasoning"] = 2
        self.assertFalse(compare.compare(rows)["overall_pass"])
        rows[-1]["reasoning"] = -1
        self.assertFalse(compare.compare(rows)["complete"])
        rows[-1]["reasoning"] = 1
        rows[-1]["passed"] = False
        self.assertFalse(compare.compare(rows)["quality_pass"])
        with self.assertRaises(ValueError):
            compare.compare(rows + rows[:1])
