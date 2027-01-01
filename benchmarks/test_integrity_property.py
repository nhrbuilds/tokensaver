"""Property 1: contradictory integrity never qualifies."""

import copy
import random
import unittest

import compare
from test_release_gate import offline_rows, session_rows

SEED = 31
ITERATIONS = 200
ABSENT = object()
FIELDS = ("fixture_modified", "fixture_changes", "fixture_verified")


def word(rng):
    return "".join(rng.choices("abcxyz./_", k=rng.randint(1, 12)))


def scalar(rng):
    return rng.choice(
        (None, True, False, 0, 1, rng.randint(-9, 9), rng.random(), "", word(rng))
    )


def bad_value(rng, field):
    """A value of `field` that alone must disqualify a modern record."""
    if field == "fixture_modified":
        return True
    if field == "fixture_changes":
        nonempty = [word(rng) for _ in range(rng.randint(1, 4))]
        non_list = rng.choice((scalar(rng), {}, {word(rng): 1}, ()))
        return rng.choice((nonempty, [scalar(rng)], non_list, ABSENT))
    while (value := scalar(rng)) is True:
        pass
    return rng.choice((value, "true", [], [True], ABSENT))


def any_value(rng, field):
    """A clean or bad value, used for the fields not forced to be bad."""
    clean = {
        "fixture_modified": rng.choice((False, ABSENT)),
        "fixture_changes": [],
        "fixture_verified": True,
    }[field]
    return clean if rng.random() < 0.7 else bad_value(rng, field)


def randomize_usage(rng, row):
    """Vary usage within the range where a clean recording still qualifies."""
    if row["enabled"]:
        total, first = rng.randint(2, 20), 1
    else:
        total, first = rng.randint(1000, 2000), 100
    row.update(
        input_including_cache=total,
        first_input=first,
        input_uncached=rng.randint(first, total),
        output=0 if row["enabled"] else rng.randint(10, 50),
        reasoning=0 if row["enabled"] else rng.randint(0, 50),
        steps=rng.randint(1, 9),
        seconds=rng.randint(0, 99),
    )


class ContradictoryIntegrityPropertyTests(unittest.TestCase):
    def test_contradictory_integrity_never_qualifies(self):
        """**Validates: Requirements 2.1, 3.2**"""
        rng = random.Random(SEED)
        offline = offline_rows()
        clean = session_rows()
        for iteration in range(ITERATIONS):
            rows = copy.deepcopy(clean)
            enabled = bool(iteration % 2)
            target = rng.choice(
                [i for i, row in enumerate(rows) if row["enabled"] is enabled]
            )
            randomize_usage(rng, rows[target])
            before = compare.release_gate(offline, rows)

            forced = rng.choice(FIELDS)
            fields = {
                name: (bad_value if name == forced else any_value)(rng, name)
                for name in FIELDS
            }
            for name, value in fields.items():
                if value is ABSENT:
                    rows[target].pop(name, None)
                else:
                    rows[target][name] = value
            recorded = copy.deepcopy(rows)
            # A non-boolean fixture_verified makes the whole recording invalid.
            mistyped = type(rows[target].get("fixture_verified", False)) is not bool
            try:
                report, error = compare.release_gate(offline, rows), None
            except ValueError as raised:
                report, error = None, str(raised)

            shown = {k: "absent" if v is ABSENT else v for k, v in fields.items()}
            with self.subTest(iteration=iteration, enabled=enabled, fields=shown):
                # The integrity fields are the only reason for disqualification.
                self.assertTrue(before["suite_pass"], before["rejections"])
                # Usage, answer and failure details stay as recorded.
                self.assertEqual(recorded, rows)
                if mistyped:
                    self.assertEqual(
                        f"row {target}: fixture_verified must be a boolean", error
                    )
                    continue
                self.assertIsNone(error)
                self.assertFalse(report["suite_pass"])
                self.assertFalse(report["acceptance"]["fixture_integrity"])
                self.assertEqual(before["groups"], report["groups"])
                self.assertEqual(before["errors"], report["errors"])


if __name__ == "__main__":
    unittest.main()
