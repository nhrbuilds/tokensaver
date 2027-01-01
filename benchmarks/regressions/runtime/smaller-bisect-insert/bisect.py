"""Standalone bisect helpers used by the frozen task fixture."""


def bisect_left(a, x, lo=0, hi=None, *, key=None):
    if lo < 0:
        raise ValueError("lo must be non-negative")
    if hi is None:
        hi = len(a)
    while lo < hi:
        mid = (lo + hi) // 2
        value = a[mid] if key is None else key(a[mid])
        if value < x:
            lo = mid + 1
        else:
            hi = mid
    return lo


def insort_left(a, x, lo=0, hi=None, *, key=None):
    target = x if key is None else key(x)
    a.insert(bisect_left(a, target, lo, hi, key=key), x)
