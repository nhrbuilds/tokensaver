import json
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import caller_replay as replay
import caller_sessions as live

SOURCE = """@handler
def outer():
    def inner():
        work()
    return inner()

def other():
    return "work"
"""


class CallerReplay(unittest.TestCase):
    def test_nested_and_literal(self):
        spans = list(replay.python_spans(SOURCE))
        self.assertEqual(spans, [(1, 5), (7, 8), (3, 4)])
        self.assertEqual(
            replay.required(SOURCE, spans, "work"),
            [
                (3, "    def inner():\n        work()"),
                (7, 'def other():\n    return "work"'),
            ],
        )
        self.assertEqual(replay.required(SOURCE, spans, "outer")[0][0], 1)
        self.assertNotIn("outer", replay.candidates(SOURCE, spans))
        self.assertEqual(
            replay.sample({"a.py": (SOURCE, spans)}),
            [("a.py", "inner"), ("a.py", "work")],
        )

    @patch("caller_replay.subprocess.run")
    def test_fallback_is_charged(self, child):
        src = "def submit():\n    ship()\n"
        task = "Which functions call `ship` in a.py?"
        suffix = "\nTask\n" + task + "\n"
        base = len(src) + len(task)
        incomplete = '\nFile "a.py" (excerpt)\n```L2-2\n    ship()\n```\n' + suffix
        whole = '\nFile "a.py"\n> def submit():\n>     ship()\n> ' + suffix
        for code, text, message, reason in (
            (0, incomplete, "", "incomplete"),
            (1, "", "over budget", "budget"),
            (0, whole, "", None),
        ):
            child.return_value = SimpleNamespace(
                returncode=code, stdout=text, stderr=message
            )
            report = replay.measure("bin", Path("."), {"a.py": (src, [(1, 2)])}, len)
            self.assertEqual(report["full"], base)
            self.assertEqual(
                report["returned"], len(text + message) + (base if reason else 0)
            )
            self.assertEqual(report["failures"], {reason: 1} if reason else {})

    def test_recorded_replays(self):
        data = json.loads(Path(__file__).with_name("caller-replay.json").read_text())
        for language in ("go", "stdlib"):
            final = data["final"][language]
            for arm in data.values():
                row = arm[language]
                for k in ("questions", "full", "corpus"):
                    self.assertEqual(row[k], final[k])
                self.assertEqual(
                    row["questions"], row["complete"] + sum(row["failures"].values())
                )
                self.assertLessEqual(row["at_least_90"], row["smaller"])
                self.assertLessEqual(row["smaller"], row["complete"])
                self.assertEqual(
                    row["saved_percent"],
                    round(100 * (1 - row["returned"] / row["full"]), 2),
                )
            self.assertNotIn("incomplete", final["failures"])

    def test_paired_sessions(self):
        rows = json.loads(Path(__file__).with_name("caller-sessions.json").read_text())
        self.assertEqual(len(rows), 9)
        final = {}
        for r in rows:
            self.assertEqual(live.CASES[r["case"]][0], r["agent"])
            self.assertEqual(r["total"], r["input"] + r["output"])
            if r.get("attempt") != "initial":
                key = r["case"], r["prepared"]
                self.assertNotIn(key, final)
                final[key] = r
        for i in range(len(live.CASES)):
            a, b = final[i, False], final[i, True]
            for k in ("fixture", "model", "effort"):
                self.assertEqual(a[k], b[k])
            self.assertFalse(b["tools"])
            self.assertTrue(b["passed"])
        for prepared, gross, fresh in [(False, 51191, 18809), (True, 17766, 13542)]:
            selected = [r for r in final.values() if r["prepared"] == prepared]
            self.assertEqual(sum(r["total"] for r in selected), gross)
            self.assertEqual(sum(r["total"] - r["cache_read"] for r in selected), fresh)
