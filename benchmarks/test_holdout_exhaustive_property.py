"""Property 6: a complete check detects any change.

**Validates: Requirements 2.10**
"""

import copy
import random
import unittest

import holdout_exhaustive

SEED = 20240606
ITERATIONS = 500
# A small pool makes repeated values, and so repeated records, common. It holds
# look-alikes of different types that a complete check must tell apart.
VALUES = ("", "a", "a ", "A", "é", "src/x.go", "1", 0, 1, 1.0, True, False, None)


def record(rng):
    return [rng.choice(VALUES) for _ in range(rng.randint(1, 4))]


def records(rng):
    """Any expected list, including empty and all-identical ones."""
    pool = [record(rng) for _ in range(rng.randint(1, 5))]
    return [copy.copy(rng.choice(pool)) for _ in range(rng.randint(0, 8))]


def dropped(rng, items):
    at = rng.randrange(len(items))
    return items[:at] + items[at + 1 :]


def added(rng, items):
    at = rng.randint(0, len(items))
    return items[:at] + [record(rng)] + items[at:]


def duplicated(rng, items):
    at = rng.randrange(len(items))
    return items[: at + 1] + items[at:]


def altered(rng, items):
    out = copy.deepcopy(items)
    row = out[rng.randrange(len(out))]
    field = rng.randrange(len(row))
    # repr separates 1, 1.0 and True, which compare equal in Python.
    row[field] = rng.choice([v for v in VALUES if repr(v) != repr(row[field])])
    return out


def reordered(rng, items):
    """Swap two records that differ, so the order really changes."""
    pairs = [
        (i, j)
        for i in range(len(items))
        for j in range(i + 1, len(items))
        if repr(items[i]) != repr(items[j])
    ]
    i, j = rng.choice(pairs)
    out = list(items)
    out[i], out[j] = out[j], out[i]
    return out


class CompleteCheckTests(unittest.TestCase):
    def test_exact_ordered_list_passes(self):
        rng = random.Random(SEED)
        for iteration in range(ITERATIONS):
            expected = records(rng)
            with self.subTest(iteration=iteration, expected=expected):
                self.assertEqual(
                    holdout_exhaustive.compare_records(
                        expected, copy.deepcopy(expected)
                    ),
                    {},
                )

    def test_any_change_fails(self):
        rng = random.Random(SEED + 1)
        mutations = (dropped, added, duplicated, altered, reordered)
        applied = dict.fromkeys(mutations, 0)
        for iteration in range(ITERATIONS):
            expected = records(rng)
            for mutate in mutations:
                if mutate is not added and not expected:
                    continue
                if mutate is reordered and len(set(map(repr, expected))) < 2:
                    continue
                changed = mutate(rng, expected)
                applied[mutate] += 1
                with self.subTest(
                    iteration=iteration,
                    mutation=mutate.__name__,
                    expected=expected,
                    changed=changed,
                ):
                    loss = holdout_exhaustive.compare_records(expected, changed)
                    self.assertTrue(loss)
                    if mutate is reordered:
                        self.assertTrue(loss["reordered_only"])
        for mutate, count in applied.items():
            self.assertGreaterEqual(count, 100, mutate.__name__)


if __name__ == "__main__":
    unittest.main()
