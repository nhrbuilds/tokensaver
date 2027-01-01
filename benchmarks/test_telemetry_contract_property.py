"""Property 4: one meaning, unknown preserved.

The table below restates the contract in the bugfix design. An analytics total
is available when the report carries it. The outcome split and follow-ups are
also unavailable unless versioned telemetry covers every call.
"""

import copy
import random
import unittest

import telemetry

SEED = 20240505
ITERATIONS = 5000

# Contract field to the analytics report field with the same meaning.
ALWAYS = {
    "mcp_calls": "calls",
    "mcp_errors": "errors",
    "mcp_failures": "failures",
    "mcp_repeats": "repeated_calls",
}
SPLIT = {
    "mcp_repeat_failures": "repeated_failed_calls",
    "mcp_repeated_successes": "repeated_successful_calls",
    "mcp_followup_successes": "recovered_calls",
}
# Report fields outside the contract, which must not reach a record.
UNRELATED = ("label", "cache_hits", "returned_bytes", "duration_us")
CATEGORIES = ("arguments", "budget", "command", "timeout")


def count(rng):
    """Mostly small, so that zero and equal values are common."""
    return rng.choice((0, 0, 1, 2, 3, rng.randint(0, 10**9)))


def failures(rng):
    kinds = rng.sample(CATEGORIES, rng.randint(0, len(CATEGORIES)))
    return {kind: count(rng) for kind in kinds}


def maybe(rng, report, key, value):
    """Set the field, set it to None, or leave it out."""
    state = rng.choices(("value", "none", "absent"), (8, 1, 1))[0]
    if state != "absent":
        report[key] = value if state == "value" else None


def usage_report(rng):
    report = {key: count(rng) for key in UNRELATED if rng.random() < 0.5}
    calls = count(rng)
    maybe(rng, report, "calls", calls)
    # Versioned telemetry covers none, some, all or more than all of the calls.
    versioned = rng.choice((0, max(calls - 1, 0), calls, calls, calls + 1))
    maybe(rng, report, "telemetry_calls", versioned)
    for source in (*ALWAYS.values(), *SPLIT.values()):
        if source == "failures":
            maybe(rng, report, source, failures(rng))
        elif source != "calls":
            maybe(rng, report, source, count(rng))
    return report


def expected_record(report):
    calls, versioned = report.get("calls"), report.get("telemetry_calls")
    covered = calls is not None and versioned is not None and versioned >= calls
    contract = {**ALWAYS, **SPLIT} if covered else ALWAYS
    record = {"mcp_telemetry_version": 2}
    for field, source in contract.items():
        if report.get(source) is not None:
            record[field] = report[source]
    return record


class TelemetryContractProperty(unittest.TestCase):
    def test_from_usage_keeps_available_values_and_omits_the_rest(self):
        """**Validates: Requirements 2.5, 2.6, 3.7**"""
        rng = random.Random(SEED)
        split_outcomes = {True: 0, False: 0}
        for iteration in range(ITERATIONS):
            report = usage_report(rng)
            original = copy.deepcopy(report)
            expected = expected_record(report)
            split_outcomes[any(field in expected for field in SPLIT)] += 1
            actual = telemetry.from_usage(report)
            context = f"seed={SEED} iteration={iteration} report={original!r}"
            self.assertEqual(expected, actual, context)
            # Equality alone would accept False for 0 or a float for an int.
            self.assertEqual(
                {key: type(value) for key, value in expected.items()},
                {key: type(value) for key, value in actual.items()},
                context,
            )
            self.assertEqual(original, report, context)
        self.assertGreaterEqual(min(split_outcomes.values()), 100, split_outcomes)


if __name__ == "__main__":
    unittest.main()
