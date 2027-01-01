import unittest

import grouped
import sessions
import workflows


class GroupedChecks(unittest.TestCase):
    def test_schedule(self):
        self.assertEqual(
            sorted(i for g in grouped.GROUPS for i in g), list(sessions.TASKS)
        )
        for g in grouped.GROUPS:
            self.assertEqual(len({workflows.client(i) for i in g}), 1)

    def test_numbering(self):
        self.assertEqual(grouped.answers("1. one\n\n2) two", 2), ["one", "two"])
        for wrong in ["1. only", "2. two\n1. one", "1. a\n1. b", "1. a\n2. b\nextra"]:
            self.assertEqual(grouped.answers(wrong, 2), ["", ""])

    def test_no_credit_for_partial_or_fallback(self):
        rows = [
            {
                "group": i,
                "tools": [],
                "effort": "low",
                "tasks": list(tasks),
                "agent": workflows.client(tasks[0]),
                "model": grouped.repairs.MODELS[workflows.client(tasks[0])],
                "enabled": on,
                "prepared": on,
                "fixture": str(i),
                "passed": [True] * len(tasks),
                "input": 10 if on else 20,
                "cache_read": 0,
                "output": 2,
                "total": 12 if on else 22,
            }
            for i, tasks in enumerate(grouped.GROUPS)
            for on in [False, True]
        ]
        rows[1]["passed"][0] = False
        rows[3]["prepared"] = False
        report = grouped.compare(rows)["all"]
        self.assertEqual(report["regressions"], 1)
        self.assertEqual(report["cheaper_all_correct"], len(grouped.GROUPS) - 2)
        for invalid in (
            rows[1:],
            rows + rows[:1],
            [dict(rows[0], fixture="mismatch")] + rows[1:],
        ):
            with self.assertRaises(ValueError):
                grouped.compare(invalid)

    def test_recorded_groups(self):
        for stage in (
            "low",
            "verification",
            "medium",
            "fresh",
            "guard",
            "final",
            "checkout",
            "lines",
            "lines_checkout",
        ):
            suite = "checkout" if stage.endswith("checkout") else "workflows"
            result = grouped.compare(grouped.recorded(stage), suite)["all"]
            self.assertEqual(result["questions"], 12 if suite == "checkout" else 24)
        original = grouped.compare(grouped.recorded("lines"))["all"]
        checkout = grouped.compare(grouped.recorded("lines_checkout"), "checkout")[
            "all"
        ]
        for key, expected in {
            "native": 537092,
            "auto": 163963,
            "questions": 36,
            "correct_auto": 35,
            "correct_native": 31,
            "regressions": 0,
            "cheaper": 8,
            "cheaper_all_correct": 7,
            "cheaper90": 0,
            "tools_native": 44,
            "tools_auto": 2,
        }.items():
            self.assertEqual(original[key] + checkout[key], expected, key)

    def test_mismatched_controls(self):
        rows = grouped.recorded("lines")
        for change in [{"one_line": False}, {"suite": "checkout"}, {"effort": "low"}]:
            with self.assertRaises(ValueError):
                grouped.compare([{**rows[0], **change}, *rows[1:]])
