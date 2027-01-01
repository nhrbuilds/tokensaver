"""Bug conditions for coverage, upper bound and holdout report claims.

Each test states the required behavior, so it fails while the defect exists.
"""

import re
import unittest
from unittest.mock import patch

import release_targets as rt
import workflow_coverage as wc
import workflows

COVERAGE = "useful-workflow-coverage"
COMPONENTS = (
    "system instructions",
    "agent instructions",
    "tool schemas",
    "user prompts",
    "tool arguments",
    "tool responses",
    "repeated context",
    "output",
    "reasoning",
    "cache reads",
    "cache writes",
    "requests",
    "failed attempts",
)


def target(key):
    return next(row for row in rt.measure() if row["key"] == key)


def pair(task, family, succeeds):
    arms = []
    for enabled in (False, True):
        arms.append(
            {
                "task": task,
                "enabled": enabled,
                "family": family,
                "fixture": "same",
                "passed": succeeds or not enabled,
                "exact": True,
                "prepared": enabled,
                "total": 40 if enabled else 100,
                "output": 10,
                "tools": [],
            }
        )
    return arms


class CoverageTargetTests(unittest.TestCase):
    def test_one_success_does_not_cover_a_whole_family(self):
        """**Validates: Requirements 2.8**"""
        rows = pair(0, "build", True) + pair(1, "build", False)
        with patch.object(workflows, "recorded", return_value=rows):
            observed = target(COVERAGE)["observed"]
        # Half of the build weight of 8, over the planned weight of 100.
        self.assertAlmostEqual(4.0, observed)

    def test_recorded_target_uses_weighted_success_over_planned_weight(self):
        """**Validates: Requirements 2.8**"""
        families = wc.measure(workflows.recorded("final"))["weights"]
        expected = sum(
            wc.WORKFLOW_WEIGHTS[name] * f["success"] / f["tasks"]
            for name, f in families.items()
            if f["tasks"]
        )  # the planned weights sum to 100, so this is already a percentage
        self.assertAlmostEqual(expected, target(COVERAGE)["observed"])


class WorkflowReportWordingTests(unittest.TestCase):
    def setUp(self):
        self.text = wc.report("final")

    def test_upper_bound_is_named_answer_output_only(self):
        """**Validates: Requirements 2.9**"""
        self.assertIn("answer-output-only theoretical upper bound", self.text.lower())

    def test_no_conclusion_about_unmeasured_components(self):
        """**Validates: Requirements 2.9**"""
        flat = " ".join(self.text.split())
        self.assertNotIn("remaining tokens sit in fixed context", flat)

    def test_every_component_is_measured_or_not_recorded(self):
        """**Validates: Requirements 2.9**"""
        for name in COMPONENTS:
            with self.subTest(component=name):
                self.assertRegex(
                    self.text,
                    re.compile(
                        rf"^\|\s*{name}\b[^|]*\|[^\n]*\b(measured|not recorded)\b",
                        re.IGNORECASE | re.MULTILINE,
                    ),
                )

    def test_followup_successes_are_not_called_proven_recovery(self):
        """**Validates: Requirements 2.7**"""
        self.assertNotIn("successful recovery rate", self.text.lower())


class HoldoutLabelTests(unittest.TestCase):
    """The frozen recordings check hand-picked facts, so they are sampled."""

    def test_preservation_evidence_is_labelled(self):
        """**Validates: Requirements 2.10**"""
        note = target("deterministic-evidence-preservation")["note"].lower()
        self.assertIn("sampled", note)
        self.assertRegex(note, r"\bcomplete(ly)?\b")

    def test_layer_b_loss_figures_are_labelled(self):
        """**Validates: Requirements 2.10**"""
        note = target("aggregate-whole-session-savings")["note"].lower()
        self.assertIn("lost facts", note)
        self.assertIn("sampled", note)


if __name__ == "__main__":
    unittest.main()
