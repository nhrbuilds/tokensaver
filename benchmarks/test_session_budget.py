"""Synthetic tests for source-free session budget analysis."""

import unittest

import session_budget
import session_summary


def pair(
    client,
    native,
    draft,
    *,
    tools=(),
    prepared=True,
    native_passed=True,
    draft_passed=True,
    native_cache=0,
    draft_cache=0,
):
    def row(total, enabled, tools, prepared, passed, cache_read):
        return {
            "agent": client,
            "enabled": enabled,
            "input": total - 10,
            "output": 10,
            "total": total,
            "cache_read": cache_read,
            "passed": passed,
            "tools": list(tools),
            "prepared": prepared,
        }

    return row(
        native, False, ("command_execution",), False, native_passed, native_cache
    ), row(draft, True, tools, prepared, draft_passed, draft_cache)


class SessionBudgetTests(unittest.TestCase):
    def test_empirical_reference_threshold_and_overhead(self):
        sample = [
            pair("codex", 1000, 80),
            pair("codex", 1000, 120),
            pair("codex", 2000, 90, tools=("command_execution",)),
            pair("claude", 1000, 100),
        ]
        result = session_budget.analyze(sample)
        codex = result["clients"]["codex"]
        self.assertEqual(codex["best_observed_no_tool_prepared_total"], 80)
        self.assertEqual(codex["no_tool_prepared_observations"], 2)
        self.assertEqual(codex["empirical_90_percent_feasible_count"], 3)
        self.assertEqual(codex["share_at_least_savings_percent"]["90"]["count"], 2)
        self.assertEqual(codex["raw_input_dominates_output_count"], 3)
        self.assertEqual(codex["draft_raw_input_tokens_median"], 80)
        self.assertEqual(codex["draft_output_tokens_median"], 10)

    def test_tool_or_unprepared_rows_do_not_set_reference(self):
        sample = [
            pair("codex", 1000, 30, tools=("command_execution",)),
            pair("codex", 1000, 40, prepared=False),
            pair("codex", 1000, 120),
        ]
        result = session_budget.analyze(sample)["clients"]["codex"]
        self.assertEqual(result["best_observed_no_tool_prepared_total"], 120)
        self.assertEqual(result["no_tool_prepared_observations"], 1)

    def test_combined_pairs_are_source_free_and_expected_size(self):
        sample = session_summary.samples()["with_source"]
        result = session_budget.analyze(sample)
        self.assertEqual(result["total_pairs"], 41)
        self.assertEqual(set(result["clients"]), {"codex", "claude"})
        self.assertEqual(sum(c["pairs"] for c in result["clients"].values()), 41)
        self.assertTrue(
            all("fixture" not in str(c) for c in result["clients"].values())
        )
        self.assertIn("not a theoretical lower bound", " ".join(result["caveats"]))

    def test_latest_edit_flag_loads_full_47_pair_sample(self):
        historical = session_budget.report()
        current = session_budget.report(latest_edits=True)
        self.assertEqual(historical["total_pairs"], 41)
        self.assertEqual(current["total_pairs"], 47)
        self.assertEqual(sum(c["pairs"] for c in current["clients"].values()), 47)

    def test_pass_regression_and_cache_adjusted_session_accounting(self):
        sample = [
            pair(
                "codex",
                1000,
                100,
                native_passed=True,
                draft_passed=True,
                native_cache=200,
                draft_cache=30,
            ),
            pair(
                "codex",
                1000,
                1200,
                native_passed=True,
                draft_passed=False,
                native_cache=100,
                draft_cache=400,
            ),
        ]
        result = session_budget.analyze(sample)["clients"]["codex"]
        self.assertEqual(result["cheaper_and_passed_count"], 1)
        self.assertEqual(result["regression_count"], 1)
        self.assertEqual(result["session_tokens_saved_including_cache_reads"], 700)
        self.assertEqual(result["session_tokens_saved_excluding_cache_reads"], 830)

    def test_no_percentage_when_the_uncached_baseline_is_zero(self):
        native, draft = pair("codex", 100, 40)
        native.update(cache_read=100, input=100, output=0)
        result = session_budget.analyze([(native, draft)])["clients"]["codex"]
        self.assertIsNone(result["session_savings_percent_excluding_cache_reads"])

    def test_rejects_bad_accounting(self):
        native, draft = pair("codex", 1000, 100)
        draft["total"] = 111
        with self.assertRaises(ValueError):
            session_budget.analyze([(native, draft)])

    def test_rejects_invalid_cache_or_pass_accounting(self):
        native, draft = pair("codex", 1000, 100)
        draft["cache_read"] = draft["input"] + 1
        with self.assertRaises(ValueError):
            session_budget.analyze([(native, draft)])
        draft["cache_read"] = 0
        draft["passed"] = 1
        with self.assertRaises(ValueError):
            session_budget.analyze([(native, draft)])


if __name__ == "__main__":
    unittest.main()
