"""Property 5: unrecorded weight earns no coverage.

**Validates: Requirements 2.8, 3.9**
"""

import random
import unittest

import workflow_coverage as wc

ITERATIONS = 500
SEED = 5
TOLERANCE = 1e-9


def pair(rng, task, family, failed=False):
    """One native and enabled pair; failed forces an unsuccessful optimization."""
    native_total = rng.randint(100, 1000)
    enabled = {
        "passed": rng.random() < 0.8,
        "exact": rng.random() < 0.8,
        "prepared": rng.random() < 0.8,
        "total": rng.randint(20, 1200),
    }
    if failed:
        flaw = rng.choice(("passed", "exact", "prepared", "total"))
        enabled[flaw] = native_total + rng.randint(0, 200) if flaw == "total" else False
    common = {
        "task": task,
        "family": family,
        "fixture": "same",
        "output": 10,
        "tools": [],
    }
    native = {
        **common,
        "enabled": False,
        "passed": True,
        "exact": True,
        "prepared": False,
        "total": native_total,
    }
    return [native, {**common, **enabled, "enabled": True}]


class ReleaseCoveragePropertyTests(unittest.TestCase):
    def test_release_coverage_is_bounded_and_failures_never_raise_it(self):
        """**Validates: Requirements 2.8, 3.9**"""
        rng = random.Random(SEED)
        families = sorted(wc.TASK_FAMILY)
        for iteration in range(ITERATIONS):
            # A small pool per case leaves families unrecorded and repeats others.
            pool = rng.sample(families, rng.randint(1, len(families)))
            rows = []
            for task in range(rng.randint(1, 20)):
                rows += pair(rng, f"t{task}", rng.choice(pool))
            before = wc.measure(rows)
            extra = pair(rng, "extra", rng.choice(families), failed=True)
            self.assertFalse(wc.successful(*extra))
            after = wc.measure(rows + extra)
            with self.subTest(seed=SEED, iteration=iteration, rows=rows, extra=extra):
                for data in (before, after):
                    release = data["release_coverage_exact"]
                    self.assertLessEqual(
                        release, data["weighted_coverage_exact"] + TOLERANCE
                    )
                    self.assertLessEqual(release, data["recorded_weight"] + TOLERANCE)
                self.assertLessEqual(
                    after["release_coverage_exact"],
                    before["release_coverage_exact"] + TOLERANCE,
                )


if __name__ == "__main__":
    unittest.main()
