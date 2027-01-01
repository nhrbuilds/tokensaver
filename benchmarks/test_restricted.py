import unittest
from unittest.mock import patch

import opencode_restricted_native as rn


class RestrictedTests(unittest.TestCase):
    def test_restricted_agent_has_only_read_and_grep(self):
        cfg = rn.config(None, None, {}, "restricted")
        self.assertNotIn("mcp", cfg)
        rules = cfg["agents"][rn.AGENT]["permissions"]
        self.assertEqual(("*", "deny"), (rules[0]["action"], rules[0]["effect"]))
        self.assertEqual(["read", "grep"], [r["action"] for r in rules[1:]])

    def test_restricted_arm_rejects_other_tools(self):
        data = {"answer": "x", "calls": [["bash", "completed", {}]], "reported_cost": 1}
        with (
            patch.object(rn.sessions, "run", return_value=dict(data)),
            patch.object(
                rn.sessions,
                "project_usage",
                return_value={"calls": 0, "errors": 0, "failures": {}},
            ),
        ):
            row = rn.trial(None, {}, "m", 6, 0, "restricted")
        self.assertEqual("ValueError", row["failure"])

    def test_score_needs_the_whole_run(self):
        def row(mode, tokens):
            return {
                "task": 6,
                "repeat": 0,
                "mode": mode,
                "model": "m",
                "run_id": "r",
                "binary_sha256": "b",
                "input_including_cache": tokens,
                "output": 0,
                "reasoning": 0,
                "passed": True,
                "format_ok": True,
            }

        rows = [row("restricted", 100), row("focus", 60)]
        got = rn.score(rows, (6,), 1)
        self.assertEqual(
            (40.0, 1, 1), (got["reduction"], got["cheaper"], got["focus_passed"])
        )
        with self.assertRaises(ValueError):
            rn.score(rows[:1], (6,), 1)


if __name__ == "__main__":
    unittest.main()
