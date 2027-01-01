"""Whole-session token accounting across the two recorded row shapes.

A recorded session row reports client token usage in one of two shapes:

- codex (workflows, standalone, focus-sessions): input (including cached
  reads), cache_read, cache_write, output, reasoning, total = input + output.
  Codex reports reasoning inside output, so adding it again would double count.
- opencode (opencode-subq-* studies): input_including_cache, input_uncached,
  output, reasoning, no recorded total. Reasoning is reported separately and
  is not inside output, so the complete session adds it once.

complete(row) returns one breakdown for either shape: cached and uncached
input, output, reasoning counted exactly once, the complete session total, and
the recorded failed and repeated attempts. Failed attempts and follow-ups are
already inside the client's input and output totals, so they are reported as
counts and never added on top. MCP counts are read through the telemetry
contract. A count a row does not record is None, and a sum over rows that
include an unknown count is also None.
"""

import telemetry

CODEX = "codex"
OPENCODE = "opencode"


def _nonneg(row, key, optional=False):
    value = row.get(key)
    if value is None and optional:
        return 0
    if type(value) is not int or value < 0:
        raise ValueError(f"{key} must be a non-negative integer, got {value!r}")
    return value


def shape(row):
    """Return the recording shape of one row, or raise on an unknown one."""
    keys = set(row)
    codex = {"input", "output", "total"} <= keys
    opencode = {"input_including_cache", "input_uncached", "output", "reasoning"} <= keys
    if codex and opencode:
        raise ValueError("row mixes codex and opencode token fields")
    if codex:
        return CODEX
    if opencode:
        return OPENCODE
    raise ValueError("ambiguous or unknown session row shape")


def _attempts(row):
    failed = row.get("failed_tools")
    if isinstance(failed, list):
        failed_count = len(failed)
    elif type(failed) is int and failed >= 0:
        failed_count = failed
    else:
        failed_count = None
    mcp = telemetry.interpret(row)
    if "mcp_errors" in row or "mcp_telemetry_version" in row:
        errors = mcp["mcp_errors"]
        if errors is None:
            failed_count = None
        else:
            failed_count = errors + (failed_count or 0)
    if "mcp_repeats" in row or "mcp_telemetry_version" in row:
        repeated = mcp["mcp_repeats"]
    else:
        repeats = row.get("repeats")
        repeated = repeats if type(repeats) is int and repeats >= 0 else None
    return failed_count, repeated


def complete(row):
    """Return the complete-session token breakdown for one recorded row.

    The result holds:
      shape, cached_input, uncached_input, output, reasoning,
      reasoning_in_output (True when reasoning is already inside output and
      must not be added again), total, failed_attempts, repeated_attempts.
    """
    kind = shape(row)
    if kind == CODEX:
        given_input = _nonneg(row, "input")
        cache_read = _nonneg(row, "cache_read", optional=True)
        cache_write = _nonneg(row, "cache_write", optional=True)
        output = _nonneg(row, "output")
        total = _nonneg(row, "total")
        reasoning = _nonneg(row, "reasoning", optional=True)
        if cache_read > given_input or cache_write > given_input:
            raise ValueError("cache reads or writes exceed input")
        if total != given_input + output:
            raise ValueError(f"total {total} is not input {given_input} plus output {output}")
        if reasoning > output:
            raise ValueError("reasoning exceeds output, which already contains it")
        cached, uncached, reasoning_in_output, total_value = cache_read, given_input - cache_read, True, total
    else:
        including = _nonneg(row, "input_including_cache")
        uncached = _nonneg(row, "input_uncached")
        output = _nonneg(row, "output")
        reasoning = _nonneg(row, "reasoning")
        if uncached > including:
            raise ValueError("uncached input exceeds input including cache")
        cached, reasoning_in_output = including - uncached, False
        total_value = including + output + reasoning
    failed, repeated = _attempts(row)
    return {
        "shape": kind,
        "cached_input": cached,
        "uncached_input": uncached,
        "output": output,
        "reasoning": reasoning,
        "reasoning_in_output": reasoning_in_output,
        "total": total_value,
        "failed_attempts": failed,
        "repeated_attempts": repeated,
    }


def session_total(row):
    """The complete session total, with reasoning counted exactly once."""
    return complete(row)["total"]


def summarize(rows):
    """Sum the breakdown over rows and report cached and uncached separately."""
    sums = {
        "sessions": 0,
        "cached_input": 0,
        "uncached_input": 0,
        "output": 0,
        "reasoning": 0,
        "total": 0,
        "failed_attempts": 0,
        "repeated_attempts": 0,
    }
    for row in rows:
        part = complete(row)
        sums["sessions"] += 1
        for key in ("cached_input", "uncached_input", "output", "reasoning", "total"):
            sums[key] += part[key]
        for key in ("failed_attempts", "repeated_attempts"):
            if sums[key] is not None:
                sums[key] = None if part[key] is None else sums[key] + part[key]
    return sums


if __name__ == "__main__":
    import json
    import sys
    from pathlib import Path

    for arg in sys.argv[1:]:
        data = json.loads(Path(arg).read_text())
        rows = data if isinstance(data, list) else data.get("rows") or next(v for v in data.values() if isinstance(v, list))
        print(arg, json.dumps(summarize(rows), sort_keys=True))
