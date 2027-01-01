"""Property 3: telemetry invariants are enforced exactly.

The oracle below restates the invariants in the bugfix design. Calls, errors
and failure categories are required; a repeat or outcome counter may be absent
(unknown), and then only the bounds between present counters apply.
"""

import random
import unittest

import telemetry

SEED = 20240504
ITERATIONS = 5000

CALLS = "mcp_calls"
ERRORS = "mcp_errors"
REPEATS = "mcp_repeats"
REPEAT_FAILURES = "mcp_repeat_failures"
REPEATED_SUCCESSES = "mcp_repeated_successes"
FOLLOWUPS = "mcp_followup_successes"
FAILURES = "mcp_failures"

REQUIRED = (CALLS, ERRORS, FAILURES)
OPTIONAL = (REPEATS, REPEAT_FAILURES, REPEATED_SUCCESSES, FOLLOWUPS)
COUNTERS = (CALLS, ERRORS, *OPTIONAL)
CATEGORIES = ("arguments", "budget", "command", "timeout")


def is_count(value):
    return isinstance(value, int) and not isinstance(value, bool) and value >= 0


def oracle(row):
    if any(key not in row for key in REQUIRED):
        return False
    if any(key in row and not is_count(row[key]) for key in COUNTERS):
        return False
    failures = row[FAILURES]
    if not isinstance(failures, dict) or not all(map(is_count, failures.values())):
        return False

    calls, errors = row[CALLS], row[ERRORS]
    repeats = row.get(REPEATS)
    repeat_failures = row.get(REPEAT_FAILURES)
    successes = row.get(REPEATED_SUCCESSES)
    followups = row.get(FOLLOWUPS)

    holds = [errors <= calls, sum(failures.values()) == errors]
    if repeats is not None:
        holds.append(repeats <= calls)
    if repeat_failures is not None:
        holds.append(repeat_failures <= errors)
        if repeats is not None:
            holds.append(repeat_failures <= repeats)
    if successes is not None:
        holds.append(successes <= calls - errors)
        if repeats is not None:
            holds.append(successes <= repeats)
    if None not in (repeats, repeat_failures, successes):
        holds.append(repeat_failures + successes <= repeats)
    if followups is not None:
        holds.append(followups <= min(errors, calls - errors))
    return all(holds)


def consistent_row(rng):
    """A record built to satisfy every invariant, with small boundary values."""
    calls = rng.randint(0, 6)
    errors = rng.randint(0, calls)
    repeats = rng.randint(0, calls)
    repeat_failures = rng.randint(0, min(errors, repeats))
    successes = rng.randint(0, min(calls - errors, repeats - repeat_failures))
    failures = {}
    for _ in range(errors):
        kind = rng.choice(CATEGORIES)
        failures[kind] = failures.get(kind, 0) + 1
    return {
        "mcp_telemetry_version": 2,
        CALLS: calls,
        ERRORS: errors,
        REPEATS: repeats,
        REPEAT_FAILURES: repeat_failures,
        REPEATED_SUCCESSES: successes,
        FOLLOWUPS: rng.randint(0, min(errors, calls - errors)),
        FAILURES: failures,
    }


def odd_value(rng):
    return rng.choice(
        (True, False, -1, -7, 0.0, 1.0, 2.5, float("nan"), None, "1", [], {})
    )


def mutate(rng, row):
    action = rng.choice(("drop", "number", "type", "category", "failures"))
    key = rng.choice(COUNTERS)
    if action == "drop":
        row.pop(rng.choice((*COUNTERS, FAILURES)), None)
    elif action == "number":
        row[key] = rng.randint(0, 8)
    elif action == "type":
        row[key] = odd_value(rng)
    elif action == "failures":
        row[FAILURES] = odd_value(rng)
    elif isinstance(row.get(FAILURES), dict):
        value = rng.choice((rng.randint(0, 4), odd_value(rng)))
        row[FAILURES][rng.choice(CATEGORIES)] = value


class TelemetryInvariantProperty(unittest.TestCase):
    def test_validate_accepts_exactly_the_consistent_records(self):
        """**Validates: Requirements 2.4**"""
        rng = random.Random(SEED)
        outcomes = {True: 0, False: 0}
        for iteration in range(ITERATIONS):
            row = consistent_row(rng)
            for _ in range(rng.randint(0, 3)):
                mutate(rng, row)
            expected = oracle(row)
            outcomes[expected] += 1
            self.assertIs(
                expected,
                telemetry.validate(row),
                f"seed={SEED} iteration={iteration} row={row!r}",
            )
        self.assertGreaterEqual(min(outcomes.values()), 100, outcomes)


if __name__ == "__main__":
    unittest.main()
