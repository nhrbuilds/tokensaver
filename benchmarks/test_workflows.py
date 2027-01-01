import unittest

import workflows


class WorkflowChecks(unittest.TestCase):
    def test_strict_wins(self):
        rows = workflows.recorded("final")
        result = workflows.compare(rows)["all"]
        self.assertEqual(result["pairs"], 24)
        self.assertEqual(result["cheaper"], 22)
        self.assertEqual(result["correct_and_cheaper"], 21)
        self.assertEqual(result["wins"], 19)
        self.assertEqual(result["regressions"], 0)
        self.assertEqual(result["wins90"], 0)
        self.assertEqual(result["saved_percent"], 61.72)
        # A lower total after a fallback, or an incorrect response, cannot earn a win.
        row = next(r for r in rows if r["task"] == 0 and r["enabled"])
        row["prepared"] = False
        self.assertEqual(workflows.compare(rows)["all"]["correct_and_cheaper"], 20)
        self.assertEqual(workflows.compare(rows)["all"]["wins"], 18)
        row["prepared"] = True
        row["passed"] = False
        report = workflows.compare(rows)["all"]
        self.assertEqual((report["wins"], report["regressions"]), (18, 1))

    def test_reject_incomplete_or_mismatched(self):
        rows = workflows.recorded("pilot")
        for incomplete in (rows[1:], rows + [rows[0]]):
            with self.assertRaises(ValueError):
                workflows.compare(incomplete)
        for key, value in [("total", 0), ("passed", 1), ("fixture", "changed"), ("agent", "unknown")]:
            with self.assertRaises(ValueError):
                workflows.compare([{**rows[0], key: value}, *rows[1:]])

    def test_balanced(self):
        rows = workflows.recorded("revision")
        for family in set(workflows.sessions.FAMILIES):
            agents = [r["agent"] for r in rows if r["family"] == family and r["enabled"]]
            self.assertGreater(agents.count("codex"), 0)
            self.assertEqual(agents.count("codex"), agents.count("claude"))

    def test_experimental_reuse(self):
        result = workflows.compare(workflows.recorded("reuse"))["all"]
        self.assertEqual(result["auto"], 330160)
        self.assertEqual(result["auto_without_read_cache"], 110902)
        self.assertEqual(result["auto_tool_calls"], 1)
        self.assertEqual(result["cheaper"], 24)
        self.assertEqual(result["correct_auto"], 21)
        self.assertEqual(result["regressions"], 2)
        self.assertEqual(result["wins"], 19)
