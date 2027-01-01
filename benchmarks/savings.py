"""Honest token-saving formulas.

Each function returns a percentage in [0, 100] and rejects a zero or negative
denominator instead of inventing a value. The formulas follow the project
plan: aggregate and per-task savings, median of per-task savings (never a
ratio of two aggregates), the frequency of tasks saving at least 90%,
accuracy regression rate, negative-saving frequency, and the theoretical
upper bound.
"""

from statistics import median


def _positive(value, name):
    if type(value) not in (int, float) or not value > 0:
        raise ValueError(f"{name} must be a positive number, got {value!r}")
    return value


def _count(value, name):
    if type(value) is not int or value < 0:
        raise ValueError(f"{name} must be a non-negative integer, got {value!r}")
    return value


def _nonnegative(value, name):
    if type(value) not in (int, float) or not value >= 0:
        raise ValueError(f"{name} must be a non-negative number, got {value!r}")
    return value


def aggregate(baseline, optimized):
    """(total baseline - total optimized) / total baseline * 100."""
    baseline = _positive(baseline, "baseline tokens")
    optimized = _nonnegative(optimized, "optimized tokens")
    return 100 * (baseline - optimized) / baseline


def per_task(baseline, optimized):
    """(task baseline - task optimized) / task baseline * 100."""
    return aggregate(baseline, optimized)


def median_savings(pairs):
    """Median of individual paired task savings.

    Large tasks must not hide regressions across many small tasks, so this is
    the median of each task's own percentage, not a ratio of sums.
    """
    rates = [per_task(a, b) for a, b in pairs]
    if not rates:
        raise ValueError("median savings needs at least one pair")
    return median(rates)


def high_saving_frequency(correct_at_90, planned):
    """Correct paired tasks saving >= 90% / total planned paired tasks * 100."""
    correct_at_90 = _count(correct_at_90, "tasks at 90%")
    planned = _positive(planned, "planned paired tasks")
    if correct_at_90 > planned:
        raise ValueError("tasks at 90% exceed planned paired tasks")
    return 100 * correct_at_90 / planned


def accuracy_regression_rate(regressed, correct_baseline):
    """Previously correct tasks that became incorrect / correct baseline * 100."""
    regressed = _count(regressed, "regressed tasks")
    correct_baseline = _positive(correct_baseline, "correct baseline tasks")
    if regressed > correct_baseline:
        raise ValueError("regressed tasks exceed correct baseline tasks")
    return 100 * regressed / correct_baseline


def negative_saving_frequency(worse, completed):
    """Tasks using more tokens after optimization / completed pairs * 100."""
    worse = _count(worse, "tasks using more tokens")
    completed = _positive(completed, "completed paired tasks")
    if worse > completed:
        raise ValueError("tasks using more tokens exceed completed pairs")
    return 100 * worse / completed


def theoretical_ceiling(native, unavoidable):
    """1 - unavoidable optimized tokens / native tokens, times 100.

    unavoidable is the optimized session tokens the caller assumes remain. The
    result is only as complete as that assumption: passing answer output alone
    gives an answer-output-only upper bound, which says nothing about other
    token components.
    """
    native = _positive(native, "native tokens")
    unavoidable = _nonnegative(unavoidable, "unavoidable optimized tokens")
    if unavoidable > native:
        raise ValueError("unavoidable tokens exceed native tokens")
    return 100 * (1 - unavoidable / native)
