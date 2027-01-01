"""Mocked tests for paid benchmark budget enforcement. No provider calls."""

import json
import tempfile
import types
import unittest
from pathlib import Path
from unittest.mock import patch

import budget
import opencode_focus_pilot as pilot
import opencode_header_ab as header_ab
import opencode_quality as quality
import opencode_restricted_native as restricted

METERED = {
    "model": "subq/x",
    "reported_cost": 0.002,
    "input_including_cache": 120,
    "output": 20,
    "reasoning": 0,
}


def metered(**changes):
    row = dict(METERED)
    for key, value in changes.items():
        if value is None:
            row.pop(key, None)
        else:
            row[key] = value
    return row


class BudgetControllerTests(unittest.TestCase):
    def controller(self, limit=1.0, **options):
        settings = {"opt_in": True, "reserve": 0.01, "ceiling": 0.05}
        settings.update(options)
        return budget.Budget(limit, "subq/x", **settings)

    def run_rows(self, rows, limit=1.0, **options):
        state = self.controller(limit=limit, **options)
        calls = []
        emitted = []
        queue = iter(rows)

        def produce(job):
            calls.append(job)
            return next(queue)

        with self.assertRaises(budget.BudgetStop) as stop:
            budget.enforce(state, range(10), produce, emitted.append)
        return state, stop.exception, calls, emitted

    def test_successful_metered_requests(self):
        state = self.controller()
        calls = []
        emitted = []
        rows = [metered(reported_cost=0.002), metered(reported_cost=0.004)]

        def produce(job):
            calls.append(job)
            return rows[len(calls) - 1]

        budget.enforce(state, range(2), produce, emitted.append)
        self.assertFalse(state.stopped)
        self.assertEqual(2, len(calls))
        self.assertEqual(0.006, round(state.spent, 6))
        # worst never drops below the reserve floor, as in the original pilot.
        self.assertEqual(0.01, state.worst)
        self.assertEqual(2, len(emitted))
        self.assertEqual(2, len(state.attempts))
        self.assertIsNone(state.reason)

    def test_missing_cost_stops_before_another_request(self):
        state, stop, calls, emitted = self.run_rows(
            [metered(reported_cost=None), metered()]
        )
        self.assertEqual(1, len(calls))
        self.assertEqual("missing_cost", stop.reason)
        self.assertIn("missing job cost", str(stop))
        self.assertEqual(1, len(emitted))
        self.assertEqual(1, len(state.attempts))

    def test_missing_token_counts_stops_before_another_request(self):
        for field in budget.TOKEN_COUNTS:
            with self.subTest(field):
                _state, stop, calls, _ = self.run_rows(
                    [metered(**{field: None}), metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("missing_token_counts", stop.reason)
                self.assertIn("missing token count", str(stop))

    def test_timeout_with_unknown_cost_stops_immediately(self):
        state, stop, calls, _ = self.run_rows(
            [{"failure": "TimeoutExpired"}, metered()], limit=1
        )
        self.assertEqual(1, len(calls))
        self.assertEqual("timeout_unknown_cost", stop.reason)
        self.assertIn("unknown cost", str(stop))
        self.assertEqual(0.01, state.spent)

    def test_known_cost_timeout_counts_toward_tolerance(self):
        timeout = {"failure": "TimeoutExpired", "reported_cost": 0.001}
        state = self.controller(limit=1, tolerated_timeouts=2)
        calls = []
        emitted = []
        rows = [
            metered(reported_cost=0.001),
            timeout,
            metered(reported_cost=0.001),
            timeout,
            metered(reported_cost=0.001),
        ]

        def produce(job):
            calls.append(job)
            return rows[len(calls) - 1]

        with self.assertRaises(budget.BudgetStop) as stop:
            budget.enforce(state, range(10), produce, emitted.append)
        self.assertEqual(4, len(calls))
        self.assertEqual("too_many_timeouts", stop.exception.reason)
        self.assertIn("2 timeouts", str(stop.exception))

    def test_invalid_response_stops(self):
        state = self.controller()
        with self.assertRaises(budget.BudgetStop) as stop:
            budget.enforce(state, [0], lambda job: "not a row", lambda row: None)
        self.assertEqual("invalid_response", stop.exception.reason)
        state, stop, calls, _ = self.run_rows(
            [{"failure": "RuntimeError"}, metered()]
        )
        self.assertEqual(1, len(calls))
        self.assertEqual("missing_cost", stop.reason)

    def test_negative_cost_stops(self):
        for value in (-0.001, -1):
            with self.subTest(value):
                _state, stop, calls, _ = self.run_rows(
                    [metered(reported_cost=value), metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("negative_cost", stop.reason)
                self.assertIn("negative job cost", str(stop))

    def test_non_finite_cost_stops(self):
        for value in (float("nan"), float("inf"), float("-inf")):
            with self.subTest(value):
                _state, stop, calls, _ = self.run_rows(
                    [metered(reported_cost=value), metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("non_finite_cost", stop.reason)
                self.assertIn("non-finite job cost", str(stop))

    def test_unexpectedly_expensive_request_stops(self):
        for value in (0.0, 0.0501, 3.0):
            with self.subTest(value):
                _state, stop, calls, _ = self.run_rows(
                    [metered(reported_cost=value), metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("unexpected_cost", stop.reason)
                self.assertIn("unexpected job cost", str(stop))

    def test_unexpected_token_metering_stops(self):
        for changes in (
            {"input_including_cache": 0},
            {"input_including_cache": -1},
            {"output": 1.5},
            {"reasoning": True},
        ):
            with self.subTest(changes):
                _state, stop, calls, _ = self.run_rows(
                    [metered(**changes), metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("unexpected_metering", stop.reason)

    def test_exhausted_budget_stops_before_any_request(self):
        state = self.controller(limit=0.01)
        calls = []
        with self.assertRaises(budget.BudgetStop) as stop:
            budget.enforce(
                state,
                range(3),
                lambda job: calls.append(job),
                lambda row: None,
            )
        self.assertEqual([], calls)
        self.assertEqual("budget_exhausted", stop.exception.reason)
        self.assertIn("before exceeding $0.01", str(stop.exception))
        self.assertEqual([], state.attempts)

    def test_exhausted_budget_stops_after_spending(self):
        state = self.controller(limit=0.15)
        calls = []
        rows = [metered(reported_cost=0.04)] * 9

        def produce(job):
            calls.append(job)
            return rows[len(calls) - 1]

        with self.assertRaises(budget.BudgetStop) as stop:
            budget.enforce(state, range(10), produce, lambda row: None)
        self.assertEqual(2, len(calls))
        self.assertEqual("budget_exhausted", stop.exception.reason)
        self.assertIn("spent $0.0800", str(stop.exception))

    def test_provider_rate_limit_stops(self):
        for reason in ("provider.free-limit", "rate_limit", "RateLimitError"):
            with self.subTest(reason):
                _state, stop, calls, _ = self.run_rows(
                    [{"failure": reason}, metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("provider_rate_limit", stop.reason)
                self.assertIn("provider or client", str(stop))

    def test_unexpected_model_selection_stops(self):
        for changes in ({"model": "other/model"}, {"provider": "other"}):
            with self.subTest(changes):
                _state, stop, calls, _ = self.run_rows(
                    [metered(**changes), metered()]
                )
                self.assertEqual(1, len(calls))
                self.assertEqual("unexpected_model", stop.reason)

    def test_records_attempts_and_preserves_completed_rows(self):
        state = self.controller()
        emitted = []
        rows = [
            metered(reported_cost=0.002),
            metered(reported_cost=None),
            metered(),
        ]
        with self.assertRaises(budget.BudgetStop):
            budget.enforce(state, range(3), lambda job: rows[job], emitted.append)
        self.assertEqual(2, len(emitted))
        self.assertEqual(rows[0], emitted[0])
        self.assertEqual(rows[1], emitted[1])
        self.assertEqual(2, len(state.attempts))
        self.assertEqual("recorded", state.attempts[0]["state"])
        self.assertEqual("stopped", state.attempts[1]["state"])
        self.assertEqual("missing_cost", state.attempts[1]["stop_reason"])
        self.assertEqual(1, state.attempts[1]["job"])
        summary = state.stop_summary()
        self.assertEqual("missing_cost", summary["stopped"])
        self.assertEqual(2, summary["attempts"])
        self.assertEqual(0.012, summary["spent"])

    def test_requires_explicit_paid_opt_in(self):
        with self.assertRaises(ValueError):
            budget.Budget(1, "subq/x")
        with self.assertRaises(ValueError):
            budget.Budget(0.1, "subq/x", opt_in=True, provider="other")
        for bad in (0, -1, float("nan"), float("inf"), True):
            with self.subTest(bad), self.assertRaises(ValueError):
                budget.Budget(bad, "subq/x", opt_in=True)

    def test_pilot_paid_stops_after_unmetered_request(self):
        rows = iter([metered(), {"failure": "TimeoutExpired"}, metered()])
        printed = []
        with (
            patch.object(pilot, "credentials"),
            patch.object(pilot.subprocess, "check_output", return_value="subq/x\n"),
            patch.object(pilot, "trial", side_effect=lambda *a, **k: next(rows)) as trial,
            patch("builtins.print", side_effect=lambda *a, **k: printed.append(a[0])),
            self.assertRaises(budget.BudgetStop) as stop,
        ):
            pilot.paid(None, Path("/unused"), "subq/x", 3, 1)
        self.assertEqual(2, trial.call_count)
        self.assertEqual("timeout_unknown_cost", stop.exception.reason)
        lines = [json.loads(line) for line in printed]
        self.assertEqual(3, len(lines))
        self.assertEqual("subq/x", lines[0]["model"])
        self.assertEqual("TimeoutExpired", lines[1]["failure"])
        self.assertEqual("timeout_unknown_cost", lines[-1]["stopped"])

    def test_quality_run_stops_after_missing_cost(self):
        opts = types.SimpleNamespace(budget=1, model="subq/x")
        rows = iter([{"failure": "RuntimeError"}, metered()])
        provenance = {"binary_sha256": "b", "script": "s", "run_id": "r"}
        with (
            patch.object(quality.pilot, "credentials"),
            patch.object(quality, "trial", side_effect=lambda *a, **k: next(rows)) as trial,
            patch("builtins.print"),
            self.assertRaises(budget.BudgetStop) as stop,
        ):
            quality.run(None, Path("/unused"), opts, provenance)
        self.assertEqual(1, trial.call_count)
        self.assertEqual("missing_cost", stop.exception.reason)

    def test_restricted_run_stops_after_missing_token_counts(self):
        opts = types.SimpleNamespace(budget=1, model="subq/x")
        rows = iter([metered(output=None), metered()])
        provenance = {"binary_sha256": "b", "script": "s", "run_id": "r"}
        with (
            patch.object(restricted.pilot, "credentials"),
            patch.object(restricted, "trial", side_effect=lambda *a, **k: next(rows)) as trial,
            patch("builtins.print"),
            self.assertRaises(budget.BudgetStop) as stop,
        ):
            restricted.run(None, Path("/unused"), opts, provenance)
        self.assertEqual(1, trial.call_count)
        self.assertEqual("missing_token_counts", stop.exception.reason)

    def test_header_run_stops_and_preserves_rows(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "out.json"
            opts = types.SimpleNamespace(
                budget=1,
                model="subq/x",
                pairs=2,
                gap=False,
                wording="X.",
                append=False,
                output=output,
            )
            first_row = {
                "arm": "current",
                "n": 0,
                "calls": 0,
                "errors": 0,
                "total": 110,
                "cost": 0.001,
                "passed": True,
                "format_ok": True,
                "answer": "ok",
            }
            second_row = {"arm": "candidate", "n": 0, "failure": "TimeoutExpired"}
            rows = iter(
                [
                    (
                        first_row,
                        metered(
                            reported_cost=0.001,
                            input_including_cache=100,
                            output=10,
                            reasoning=0,
                        ),
                    ),
                    (second_row, {"model": "subq/x", "failure": "TimeoutExpired"}),
                ]
            )
            provenance = {
                "model": "subq/x",
                "run_id": "r",
                "binary_sha256": "b",
                "script": "s",
            }
            with (
                patch.object(header_ab.pilot, "credentials"),
                patch.object(
                    header_ab, "trial", side_effect=lambda *a, **k: next(rows)
                ) as trial,
                self.assertRaises(budget.BudgetStop) as stop,
            ):
                header_ab.run(None, Path("/unused"), opts, provenance)
            self.assertEqual(2, trial.call_count)
            self.assertEqual("timeout_unknown_cost", stop.exception.reason)
            saved = json.loads(output.read_text())
            self.assertEqual(2, len(saved["rows"]))
            self.assertEqual(second_row, saved["rows"][1])
            self.assertEqual("timeout_unknown_cost", saved["stopped"])


if __name__ == "__main__":
    unittest.main()
