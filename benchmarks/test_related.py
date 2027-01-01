import json
import unittest
from pathlib import Path

import related
import related_replay


def recorded(name):
    return json.loads(Path(related.__file__).with_name(name + ".json").read_text())


class RelatedTests(unittest.TestCase):
    def test_cycle_and_depth(self):
        source = """@wrap
def public():
    return _a()

def _a():
    return public() or _b()

def _b():
    return _c()

def _c():
    return _d()

def _d():
    return 1
"""
        [(entry, bodies)] = list(related_replay.graph(source))
        self.assertEqual(entry, "public")
        self.assertEqual(len(bodies), 4)
        self.assertIn("@wrap", "".join(bodies))
        self.assertNotIn("def _d", "".join(bodies))
        for fence in ("```", "~~~"):
            prefix = "Read more if a needed fact is missing.\n"
            prompt = f"{prefix}{fence}\n{source}\n{fence}\n\nTask\n{source}"
            self.assertTrue(related_replay.complete(prompt, bodies))
            for body in bodies:
                self.assertFalse(
                    related_replay.complete(prompt.replace(body, "", 1), bodies)
                )
        self.assertTrue(
            related_replay.complete("> " + source.replace("\n", "\n> "), bodies)
        )

    def test_live_pairs(self):
        initial = recorded("related")
        repeats = recorded("related-repeat")
        self.assertEqual(
            [(r["case"], r["enabled"]) for r in initial],
            [
                (c.name, enabled)
                for c in related.CASES
                for enabled in (c.first, not c.first)
            ],
        )
        self.assertEqual([r["case"] for r in repeats], [c.name for c in related.CASES])
        for i, row in enumerate(repeats):
            pair = initial[i * 2 : i * 2 + 2]
            for key in ("fixture", "agent", "model", "effort"):
                self.assertEqual([r.get(key) for r in pair], [row.get(key)] * 2)
            self.assertTrue(row["enabled"])
            self.assertTrue(row["passed"])
            self.assertFalse(row["tools"])
        for row in initial + repeats:
            self.assertNotIn("answer", row)
            self.assertIs(type(row["passed"]), bool)
            total = row["input"] + row["output"]
            if row["agent"] == "opencode":
                self.assertTrue(row["model"].endswith("-free"))
                self.assertEqual(row["usd"], 0)
                total += row["reasoning"]
            self.assertEqual(row["total"], total)
        self.assertEqual(sum(r["passed"] for r in initial if not r["enabled"]), 2)
        self.assertEqual(sum(r["passed"] for r in initial if r["enabled"]), 4)

    def test_new_library_tasks(self):
        rows = recorded("related-stdlib")
        self.assertEqual(len(rows), 6)
        for i, name in enumerate(("patterns", "ranges", "brackets")):
            a, b = rows[i * 2 : i * 2 + 2]
            self.assertEqual(a["case"], name)
            for key in ("case", "fixture", "model", "agent", "effort"):
                self.assertEqual(a.get(key), b.get(key))
            self.assertEqual({a["enabled"], b["enabled"]}, {True, False})
            for row in (a, b):
                self.assertNotIn("answer", row)
                if row["enabled"]:
                    self.assertTrue(row["passed"])
                    self.assertEqual(row["tools"], [])
                total = row["input"] + row["output"]
                if row["agent"] == "opencode":
                    self.assertTrue(row["model"].endswith("-free"))
                    self.assertEqual(row["usd"], 0)
                    total += row["reasoning"]
                self.assertEqual(row["total"], total)
        self.assertEqual(sum(r["passed"] for r in rows), 5)

    def test_grouped_replay_ignores_questions(self):
        code = "def public(): return _shared()"
        prompt = (
            "Read more if a needed fact is missing.\n~~~\n"
            + code
            + "\n~~~\n\nAnswer each question independently in order.\n1. def _shared(): return 7\n"
        )
        self.assertTrue(related_replay.complete(prompt, [code]))
        self.assertFalse(
            related_replay.complete(prompt, [code, "def _shared(): return 7"])
        )
