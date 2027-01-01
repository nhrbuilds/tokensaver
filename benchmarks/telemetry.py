"""The retry telemetry contract, version 2.

Every runner records these fields with the same meaning, and every consumer
reads them here. An unavailable measurement is left out of a record and reads
as None. It is never recorded as zero.

mcp_calls               MCP calls
mcp_errors              calls that failed
mcp_failures            failed calls by category
mcp_repeats             all calls repeating an earlier tool and arguments
mcp_repeat_failures     failed calls whose identical earlier call also failed
mcp_repeated_successes  repeated calls that succeeded; the earlier outcome may
                        differ
mcp_followup_successes  successes after a failure of the same operation; this
                        does not prove recovery

kiro_sessions.py counts client tool names and is outside this contract.
"""

VERSION = 2

# Contract field to the name of the same measurement in an analytics total.
_ALWAYS = {
    "mcp_calls": "calls",
    "mcp_errors": "errors",
    "mcp_failures": "failures",
    "mcp_repeats": "repeated_calls",
}
# Known only when every call was recorded with versioned telemetry.
_SPLIT = {
    "mcp_repeat_failures": "repeated_failed_calls",
    "mcp_repeated_successes": "repeated_successful_calls",
    "mcp_followup_successes": "recovered_calls",
}
_COUNTERS = tuple(name for name in (*_ALWAYS, *_SPLIT) if name != "mcp_failures")


def _count(value):
    """A nonnegative integer. A boolean is not a count."""
    return type(value) is int and value >= 0


def from_usage(usage):
    """Return the contract fields one analytics usage report can support."""
    fields = dict(_ALWAYS)
    versioned = usage.get("telemetry_calls")
    calls = usage.get("calls")
    if _count(versioned) and _count(calls) and versioned >= calls:
        fields.update(_SPLIT)
    row = {"mcp_telemetry_version": VERSION}
    row.update(
        (name, usage[source])
        for name, source in fields.items()
        if usage.get(source) is not None
    )
    return row


def validate(row):
    """True if the recorded telemetry satisfies every invariant.

    Calls, errors and failure categories are required. A repeat or outcome
    counter may be absent, which means unknown; each invariant then applies to
    the counters that are present. A present value must be a real count.
    """
    if any(name in row and not _count(row[name]) for name in _COUNTERS):
        return False
    calls, errors = row.get("mcp_calls"), row.get("mcp_errors")
    failures = row.get("mcp_failures")
    if not (
        calls is not None
        and errors is not None
        and isinstance(failures, dict)
        and all(_count(n) for n in failures.values())
        and sum(failures.values()) == errors <= calls
    ):
        return False
    succeeded = calls - errors
    repeats = row.get("mcp_repeats")
    failed = row.get("mcp_repeat_failures")
    repeated_ok = row.get("mcp_repeated_successes")
    followups = row.get("mcp_followup_successes")

    def within(value, *limits):
        return value is None or all(limit is None or value <= limit for limit in limits)

    # An absent part of the sum counts as zero: the other part alone must fit.
    return (
        within(repeats, calls)
        and within(failed, errors, repeats)
        and within(repeated_ok, succeeded, repeats)
        and within((failed or 0) + (repeated_ok or 0), repeats)
        and within(followups, errors, succeeded)
    )


def interpret(row):
    """Read a recorded row, old or current. Unknown values are None.

    This gives a row's values their meaning; validate checks their consistency.
    """
    out = dict.fromkeys((*_ALWAYS, *_SPLIT))
    version = row.get("mcp_telemetry_version")
    if version is not None and version != VERSION:
        return out
    for name in _COUNTERS:
        if _count(row.get(name)):
            out[name] = row[name]
    if isinstance(row.get("mcp_failures"), dict):
        out["mcp_failures"] = dict(row["mcp_failures"])
    # The interim runner, which wrote no version, stored the failure-only
    # count in mcp_repeats, so its count of all repeats is unknown.
    if (
        version is None
        and "mcp_repeated_successes" in row
        and out["mcp_repeats"] is not None
        and out["mcp_repeats"] == out["mcp_repeat_failures"]
    ):
        out["mcp_repeats"] = None
    return out
