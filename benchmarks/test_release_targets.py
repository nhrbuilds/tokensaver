import unittest
from pathlib import Path
from unittest import mock

import release_targets as rt

DOC = Path(__file__).with_name("RELEASE_TARGETS.md")


class ReleaseTargetsTests(unittest.TestCase):
    def test_thresholds_match_the_plan_without_weakening(self):
        self.assertEqual(
            {
                "deterministic-evidence-preservation": ("Deterministic evidence preservation", "at-least", 100.0, "100%"),
                "known-unresolved-correctness-regressions": ("Known unresolved correctness regressions", "exactly", 0, "0"),
                "paired-accuracy-regressions": ("Paired accuracy regressions", "exactly", 0, "0"),
                "paired-exact-format-regressions": ("Paired exact-format regressions", "exactly", 0, "0"),
                "useful-workflow-coverage": ("Useful workflow coverage", "at-least", 90.0, "≥90%"),
                "aggregate-whole-session-savings": ("Aggregate whole-session savings", "at-least", 90.0, "≥90%"),
                "median-whole-session-savings": ("Median whole-session savings", "at-least", 90.0, "≥90%"),
                "correct-tasks-at-90": ("Correct tasks saving at least 90%", "at-least", 80.0, "≥80%"),
                "tasks-with-negative-savings": ("Tasks with negative savings", "at-most", 5.0, "≤5%"),
                "failed-mcp-calls": ("Failed MCP calls", "below", 5.0, "<5%"),
                "repeated-identical-failures": ("Repeated identical failures", "below", 1.0, "<1%"),
                "invalid-recovery-suggestions": ("Invalid recovery suggestions", "exactly", 0, "0"),
                "benchmark-provenance-validation": ("Benchmark provenance validation", "at-least", 100.0, "100%"),
                "supported-client-setup": ("Supported client setup success", "at-least", 100.0, "100% of verified configurations"),
            },
            rt.TARGETS,
        )

    def test_comparisons(self):
        self.assertEqual("met", rt.compare_target("at-least", 90.0, 90.0))
        self.assertEqual("not met", rt.compare_target("at-least", 90.0, 89.999999))
        self.assertEqual("met", rt.compare_target("at-most", 5.0, 5.0))
        self.assertEqual("not met", rt.compare_target("at-most", 5.0, 5.000001))
        self.assertEqual("met", rt.compare_target("below", 1.0, 0.0))
        self.assertEqual("not met", rt.compare_target("below", 1.0, 1.0))
        self.assertEqual("met", rt.compare_target("exactly", 0, 0))
        self.assertEqual("not met", rt.compare_target("exactly", 1, 0))
        self.assertEqual("unverified", rt.compare_target("at-least", 90.0, None))

    def test_holdout_observations_are_separate_from_unique_inputs(self):
        summary = rt.holdout_summary()
        self.assertEqual(170, summary["observations"])
        self.assertEqual(138, summary["unique_inputs"])
        self.assertEqual(139, summary["unique_input_fact_pairs"])
        self.assertEqual(0, summary["lost"])
        _, note = rt.deterministic_evidence()
        for want in (
            "sampled",
            "170 observations",
            "138 unique input hashes",
            "139 distinct input/fact-hash pairs",
            "not a release gate",
        ):
            self.assertIn(want, note)

    def test_preservation_target_uses_complete_checks_only(self):
        checks = rt.exhaustive_summary()
        self.assertEqual((20, 20), (checks["cases"], checks["complete"]))
        percent, note = rt.deterministic_evidence()
        self.assertEqual(100.0, percent)
        self.assertIn("20 of 20 synthetic cases", note)
        for name in checks["incomplete"]:
            self.assertIn(name, note)
        row = {r["key"]: r for r in rt.measure()}["deterministic-evidence-preservation"]
        self.assertEqual("met", row["status"])

    def test_preservation_is_unverified_for_a_stale_recording(self):
        with mock.patch.object(
            rt.replay_sources, "digest", return_value="0" * 64
        ):
            percent, note = rt.deterministic_evidence()
            row = {r["key"]: r for r in rt.measure()}[
                "deterministic-evidence-preservation"
            ]
        self.assertIsNone(percent)
        self.assertIn("stale", note)
        self.assertEqual("unverified", row["status"])

    def test_mcp_evidence_uses_failure_specific_telemetry_and_model_identity(self):
        data = rt.mcp_evidence()
        self.assertEqual((404, 170), (data["calls"], data["errors"]))
        self.assertAlmostEqual(42.07920792079208, data["failed_percent"], places=8)
        self.assertNotEqual(42.08, data["failed_percent"])
        self.assertIsNone(data["repeated_percent"])
        self.assertFalse(data["repeated_known"])
        self.assertEqual("subq/subq-savant-1.5", data["model"])
        self.assertGreater(data["reported_cost"], 0)
        failed_note = rt.mcp_failed_note(data)
        self.assertIn("not the release gate", failed_note)
        self.assertIn("subq/subq-savant-1.5", failed_note)
        self.assertNotIn("free model", failed_note.lower())
        self.assertIn("unknown", rt.mcp_repeated_note(data))

    def test_target_consistency_without_hardcoding_pass_counts(self):
        rows = rt.measure()
        self.assertEqual(len(rt.TARGETS), len(rows))
        counts = {"met": 0, "not met": 0, "unverified": 0}
        for row in rows:
            name, kind, threshold, _ = rt.TARGETS[row["key"]]
            self.assertEqual(name, row["name"])
            self.assertEqual(
                rt.compare_target(kind, threshold, row["observed"]), row["status"]
            )
            counts[row["status"]] += 1
        text = rt.report()
        self.assertIn(f"{counts['met']} of {len(rows)} targets are met", text)
        self.assertIn(f"{counts['not met']} are not met", text)
        self.assertIn(f"{counts['unverified']} are unverified", text)
        self.assertLess(counts["met"], len(rows))

    def test_missing_data_is_unknown_not_a_pass(self):
        rows = rt.measure()
        statuses = {row["key"]: row["status"] for row in rows}
        values = {row["key"]: row["observed"] for row in rows}
        for key in (
            "repeated-identical-failures",
            "invalid-recovery-suggestions",
            "benchmark-provenance-validation",
            "supported-client-setup",
        ):
            self.assertEqual("unverified", statuses[key], key)
            self.assertIsNone(values[key], key)
        self.assertEqual("not met", statuses["failed-mcp-calls"])

    def test_supported_client_artifact_is_not_hardcoded(self):
        rows = {row["key"]: row for row in rt.measure()}
        row = rows["supported-client-setup"]
        self.assertEqual("unverified", row["status"])
        self.assertIsNone(row["observed"])
        for phrase in ("Configuration parsing", "client discovery", "real tool invocation"):
            self.assertIn(phrase, row["note"])

    def test_checked_in_report_is_current(self):
        self.assertEqual(rt.report(), DOC.read_text())


if __name__ == "__main__":
    unittest.main()
