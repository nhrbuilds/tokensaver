import unittest
from pathlib import Path

import sessions
import workflow_coverage as wc
import workflows

DOC = Path(__file__).with_name("WORKFLOW_COVERAGE.md")


def row(task, enabled, **changes):
    base = {
        "task": task,
        "enabled": enabled,
        "family": "build",
        "fixture": "same",
        "passed": True,
        "exact": True,
        "prepared": enabled,
        "total": 100 if not enabled else 40,
        "output": 10,
        "tools": [],
    }
    base.update(changes)
    return base


class WorkflowCoverageTests(unittest.TestCase):
    def test_weights_match_the_plan_table(self):
        self.assertEqual(
            {
                "source-understanding": 15,
                "code-navigation": 10,
                "bug-diagnosis": 12,
                "feature-implementation": 12,
                "refactoring": 10,
                "build-failures": 8,
                "testing": 8,
                "git-review": 7,
                "configuration": 5,
                "logs": 5,
                "multi-file-change": 4,
                "documentation": 2,
                "infrastructure": 2,
            },
            wc.WORKFLOW_WEIGHTS,
        )
        self.assertEqual(100, sum(wc.WORKFLOW_WEIGHTS.values()))

    def test_every_recorded_family_is_mapped(self):
        for family in set(sessions.FAMILIES):
            self.assertIn(family, wc.TASK_FAMILY)
        for target in wc.TASK_FAMILY.values():
            self.assertIn(target, wc.WORKFLOW_WEIGHTS)

    def test_recorded_final_workflows(self):
        data = wc.measure(workflows.recorded("final"))
        self.assertEqual(24, data["tasks"])
        self.assertEqual(18, data["tasks_successful"])
        self.assertEqual(82.0, data["weighted_coverage"])
        self.assertEqual(76.92, data["unweighted_coverage"])
        self.assertEqual(75.0, data["task_coverage"])
        self.assertEqual(95.83, data["completion_rate"])
        self.assertEqual(87.5, data["completion_native"])
        self.assertEqual(0, data["regressions"])
        self.assertEqual(100.0, data["adoption_prepared"])
        self.assertEqual(25.0, data["adoption_called"])
        self.assertEqual(0, data["tasks_90"])
        self.assertEqual(8.33, data["consuming_more_percent"])
        self.assertEqual(61.72, data["aggregate_savings"])
        self.assertEqual(62.85, data["uncached_savings"])
        self.assertEqual(53.85, data["median_savings"])
        self.assertEqual(0.0, data["accuracy_regression_rate"])
        self.assertEqual(0, data["format_regressions"])
        self.assertEqual(0.0, data["format_regression_rate"])
        self.assertEqual(42.08, data["mcp_failed_percent"])
        self.assertIsNone(data["mcp_recovery_rate"])
        self.assertEqual(1341, data["answer_tokens"])
        self.assertEqual(99.87, data["ceiling_answers"])
        self.assertEqual(72.56, data["weighted_task_success_rate"])
        self.assertEqual(59.5, data["release_coverage"])
        self.assertIsNone(data["release_qualified_coverage"])
        self.assertEqual(
            data["correctness_preserving_savings"],
            round(data["correctness_preserving_savings_exact"], 2),
        )
        self.assertLessEqual(
            data["correctness_preserving_savings_exact"],
            data["aggregate_savings_exact"],
        )
        self.assertEqual(82, data["recorded_weight"])
        self.assertEqual(18, data["missing_weight"])
        self.assertEqual([], data["observed_failures"])
        self.assertEqual(
            ["bug-diagnosis", "multi-file-change", "infrastructure"], data["missing"]
        )
        text = wc.report("final")
        for want in (
            "Weighted family-presence coverage (at least one successful task per family)",
            "Weighted task success rate (recorded families)",
            "| Release coverage (historical;",
            "| Release-qualified coverage | unknown",
            "| Total planned weight | 100 |",
            "| Correctness-preserving savings |",
            "Uncached whole-session savings",
            "Formatting regression rate",
            "Failed MCP calls (historical sample, separate denominator)",
            "Observed follow-up success after a failure (historical sample)",
            "Observed failures: none.",
            "Not recorded: bug-diagnosis, multi-file-change, infrastructure.",
            "Denominators are kept separate",
            "is not whole-session savings",
        ):
            self.assertIn(want, text)
        self.assertEqual(
            ["bug-diagnosis", "multi-file-change", "infrastructure"],
            data["missing"],
        )

    def test_a_successful_task_needs_all_four_conditions(self):
        base = (row(0, False), row(0, True))
        self.assertTrue(wc.successful(*base))
        for change in (
            {"passed": False},
            {"exact": False},
            {"prepared": False},
            {"total": 100},
            {"total": 150},
        ):
            native, enabled = row(0, False), row(0, True, **change)
            with self.subTest(change):
                self.assertFalse(wc.successful(native, enabled))

    def test_unsuccessful_pairs_earn_no_preserving_savings(self):
        rows = [
            row(0, False),
            row(0, True),  # successful: charged 40
            row(1, False),
            row(1, True, passed=False),  # charged the native 100
            row(2, False),
            row(2, True, total=160),  # charged the enabled 160
        ]
        data = wc.measure(rows)
        self.assertAlmostEqual(0.0, data["correctness_preserving_savings_exact"])
        self.assertAlmostEqual(20.0, data["aggregate_savings_exact"])
        self.assertAlmostEqual(8 / 3, data["release_coverage_exact"])

    def test_routing_without_use_is_not_a_saving(self):
        rows = [row(0, False), row(0, True, prepared=False)]
        data = wc.measure(rows)
        self.assertEqual(0, data["tasks_successful"])
        self.assertEqual(0.0, data["weighted_coverage"])

    def test_rejects_bad_schedules(self):
        with self.assertRaises(ValueError):
            wc.measure([row(0, False), row(0, True), row(1, False)])
        with self.assertRaises(ValueError):
            wc.measure([row(0, False), row(0, True), row(0, True)])
        with self.assertRaises(ValueError):
            wc.measure([row(0, False), row(0, True, fixture="other")])
        with self.assertRaises(ValueError):
            wc.measure([row(0, False, family="unknown"), row(0, True, family="unknown")])

    def test_support_counts_come_from_the_coverage_table(self):
        data = wc.support()
        self.assertEqual(
            {"analyzer": 44, "filter": 6, "generic": 3, "passthrough": 7},
            data["counts"],
        )
        self.assertEqual(60, data["total"])
        self.assertEqual(53, data["supported"])
        self.assertEqual(88.33, data["percent"])

    def test_checked_in_report_is_current(self):
        self.assertEqual(wc.report("final"), DOC.read_text())


if __name__ == "__main__":
    unittest.main()
