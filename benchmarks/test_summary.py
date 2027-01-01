import unittest

import session_summary
import symbol_questions


class RecordedTests(unittest.TestCase):
    def test_symbol_locations(self):
        draft = (
            '> "a.go":3-5\n> func pay() {\n>   send()\n> }\n'
            '> "b.go":2 in "run"[1-3]: pay()\n>   3: pay()\n'
        )
        self.assertEqual(
            symbol_questions.evidence(draft),
            {
                ("a.go", 3): "func pay() {",
                ("a.go", 4): "  send()",
                ("a.go", 5): "}",
                ("b.go", 2): "pay()",
                ("b.go", 3): "pay()",
            },
        )

    def test_report_keeps_failures(self):
        report = session_summary.report()["all"]
        self.assertEqual(report["tokens"], [1303194, 499548])
        self.assertEqual(report["passed"], [29, 32])
        self.assertEqual(report["cheaper"], 31)
        self.assertEqual(report["cheaper_and_passed"], 30)
        self.assertEqual(report["cheaper_and_both_passed"], 27)
        self.assertEqual(report["saved_at_least_90"], 0)

    def test_expanded_report(self):
        groups = session_summary.report()
        total = groups["expanded"]
        self.assertEqual(total["pairs"], 37)
        self.assertEqual(total["tokens"], [1448439, 560192])
        self.assertEqual(total["regressions"], 0)
        self.assertEqual(total["cheaper_and_passed"], 34)
        self.assertEqual(total["cheaper_and_both_passed"], 30)
        self.assertEqual(total["saved_at_least_90"], 0)
        self.assertEqual(groups["expanded_no_draft_tools"]["pairs"], 31)
        self.assertEqual(groups["expanded_no_draft_tools"]["tool_calls"], [62, 0])

    def test_includes_named_regression(self):
        groups = session_summary.report()
        self.assertEqual(groups["named"]["tokens"], [91011, 103783])
        self.assertEqual(groups["with_named"]["tokens"], [1539450, 663975])
        self.assertEqual(groups["with_named"]["cheaper_and_passed"], 35)
        self.assertEqual(groups["with_named"]["passed"], [33, 38])

    def test_multi_name_studies_keep_opt_in_regressions_visible(self):
        groups = session_summary.report()
        default = groups["with_source"]
        self.assertEqual(default["tokens"], [1607972, 715160])
        self.assertEqual(default["pairs"], 41)
        self.assertEqual(default["cheaper_and_passed"], 36)
        self.assertEqual(default["passed"], [35, 40])
        self.assertEqual(default["regressions"], 0)
        self.assertEqual(groups["including_traces"]["regressions"], 1)
        self.assertEqual(groups["including_pilot"]["regressions"], 2)
        self.assertEqual(groups["including_pilot"]["tokens"], [1669601, 824098])

    def test_edit_groups_reuse_controls_only_across_reports(self):
        groups = session_summary.report()
        first = groups["with_initial_edits"]
        latest = groups["with_latest_edits"]
        self.assertEqual(first["tokens"], [1913764, 807128])
        self.assertEqual(latest["tokens"], [1913764, 806957])
        self.assertEqual(latest["pairs"], 47)
        self.assertEqual(latest["cheaper"], 43)
        self.assertEqual(latest["cheaper_and_passed"], 41)
        self.assertEqual(latest["passed"], [40, 45])
        self.assertEqual(latest["saved_at_least_90"], 0)
        self.assertEqual(latest["tool_calls"], [109, 11])

    def test_reject_mismatches(self):
        row = {
            "case": "one",
            "agent": "codex",
            "model": "test",
            "enabled": False,
            "passed": True,
            "total": 101,
            "input": 91,
            "cache_read": 1,
            "output": 10,
            "fixture": "stable",
        }
        for changes in (
            {"total": 102},
            {"model": "other"},
            {"fixture": "changed"},
            {"enabled": False},
        ):
            with self.assertRaises(ValueError):
                session_summary.pairs(
                    [row, {**row, "enabled": True, **changes}], "case", 1
                )
