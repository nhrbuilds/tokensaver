"""Offline empirical input-budget analysis for the combined session pairs.

This reports observed accounting from the checked-in sample. The minimum
prepared no-tool total is an empirical comparison point, not a theoretical
floor or a prediction for another prompt, model, or provider run.
"""

import argparse
import json
from collections import defaultdict
from statistics import median

import session_summary

SAVING_THRESHOLDS = (10, 25, 50, 75, 90)


def _number(value, field):
    if type(value) is not int or value < 0:
        raise ValueError(f"invalid {field}")
    return value


def analyze(sample):
    """Build per-client measured overhead and empirical reference breakdowns."""
    if not sample:
        raise ValueError("empty session sample")
    clients = defaultdict(list)
    for native, draft in sample:
        client = native.get("agent")
        if client not in ("codex", "claude") or draft.get("agent") != client:
            raise ValueError("unmatched client")
        for row in (native, draft):
            _number(row.get("input"), "input")
            _number(row.get("output"), "output")
            _number(row.get("total"), "total")
            cache_read = _number(row.get("cache_read"), "cache_read")
            if cache_read > row["input"] or type(row.get("passed")) is not bool:
                raise ValueError("invalid session accounting")
            if not row["input"] or row["total"] != row["input"] + row["output"]:
                raise ValueError("invalid total")
        clients[client].append((native, draft))

    result = {}
    for client in ("codex", "claude"):
        pairs = clients[client]
        if not pairs:
            continue
        references = [
            draft["total"]
            for _, draft in pairs
            if not draft.get("tools") and draft.get("prepared", True) is True
        ]
        if not references:
            raise ValueError(f"no prepared no-tool observations for {client}")
        reference = min(references)
        savings = [1 - draft["total"] / native["total"] for native, draft in pairs]
        threshold_shares = {}
        for threshold in SAVING_THRESHOLDS:
            count = sum(
                100 * draft["total"] <= (100 - threshold) * native["total"]
                for native, draft in pairs
            )
            threshold_shares[str(threshold)] = {
                "count": count,
                "percent": round(100 * count / len(pairs), 2),
            }
        comparisons = []
        for native, _ in pairs:
            budget = native["total"] / 10
            comparisons.append(
                {
                    "native_total": native["total"],
                    "90_percent_target_tokens": budget,
                    "empirical_reference_tokens": reference,
                    "headroom_tokens": round(budget - reference, 1),
                    "feasible_vs_reference": reference <= budget,
                }
            )
        input_dominates = sum(draft["input"] > draft["output"] for _, draft in pairs)
        native_total = sum(native["total"] for native, _ in pairs)
        draft_total = sum(draft["total"] for _, draft in pairs)
        native_ex_cache = sum(
            native["total"] - native["cache_read"] for native, _ in pairs
        )
        draft_ex_cache = sum(draft["total"] - draft["cache_read"] for _, draft in pairs)
        cheaper_passed = sum(
            draft["total"] < native["total"] and draft["passed"]
            for native, draft in pairs
        )
        regressions = sum(
            native["passed"] and not draft["passed"] for native, draft in pairs
        )
        result[client] = {
            "pairs": len(pairs),
            "best_observed_no_tool_prepared_total": reference,
            "no_tool_prepared_observations": len(references),
            "native_total_tokens": native_total,
            "draft_total_tokens": draft_total,
            "session_tokens_saved_including_cache_reads": native_total - draft_total,
            "session_savings_percent_including_cache_reads": round(
                100 * (native_total - draft_total) / native_total, 2
            ),
            "native_total_tokens_excluding_cache_reads": native_ex_cache,
            "draft_total_tokens_excluding_cache_reads": draft_ex_cache,
            "session_tokens_saved_excluding_cache_reads": native_ex_cache
            - draft_ex_cache,
            "session_savings_percent_excluding_cache_reads": round(
                100 * (native_ex_cache - draft_ex_cache) / native_ex_cache, 2
            )
            if native_ex_cache
            else None,
            "cheaper_and_passed_count": cheaper_passed,
            "regression_count": regressions,
            "native_passed_count": sum(native["passed"] for native, _ in pairs),
            "draft_passed_count": sum(draft["passed"] for _, draft in pairs),
            "median_pair_savings_percent": round(100 * median(savings), 2),
            "share_at_least_savings_percent": threshold_shares,
            "empirical_90_percent_feasible_count": sum(
                comparison["feasible_vs_reference"] for comparison in comparisons
            ),
            "empirical_90_percent_feasible_percent": round(
                100 * sum(c["feasible_vs_reference"] for c in comparisons) / len(pairs),
                2,
            ),
            "per_pair_90_percent_reference_check": comparisons,
            "draft_raw_input_tokens_median": median(
                draft["input"] for _, draft in pairs
            ),
            "draft_output_tokens_median": median(draft["output"] for _, draft in pairs),
            "raw_input_dominates_output_count": input_dominates,
            "raw_input_dominates_output_percent": round(
                100 * input_dominates / len(pairs), 2
            ),
        }
    return {
        "sample": f"session_summary {len(sample)} matched pairs",
        "total_pairs": len(sample),
        "clients": result,
        "caveats": [
            "The reference is the lowest observed prepared no-tool total in this sample.",
            "It is an empirical comparison point, not a theoretical lower bound.",
            "The recorded pairs span tasks and prompt versions; they are not a random sample.",
            "Provider token accounting, cache treatment, and future prompts can differ.",
        ],
    }


def report(latest_edits=False):
    key = "with_latest_edits" if latest_edits else "with_source"
    return analyze(session_summary.samples()[key])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--latest-edits",
        action="store_true",
        help="include the current 47-pair sample with the latest edit study",
    )
    args = parser.parse_args()
    print(json.dumps(report(args.latest_edits), indent=2, sort_keys=True))
