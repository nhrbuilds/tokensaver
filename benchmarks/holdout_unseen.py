"""Fresh unseen workloads kept apart from the historical holdout suite.

These original workloads cover bug diagnosis, multi-file changes and
infrastructure. They were authored after the historical 118-workload holdout
was frozen and are recorded separately so historical observation counts stay
preserved. Run from the repository root:

    python3 -B benchmarks/holdout_unseen.py > benchmarks/holdout-unseen.json
"""

import json

import holdout_suite
from holdout import evaluate, totals


def families():
    return [
        ("bug-diagnosis", holdout_suite.bug_diagnosis_cases),
        ("multi-file-change", holdout_suite.multi_file_change_cases),
        ("infrastructure", holdout_suite.infrastructure_cases),
    ]


def cases():
    for family, make in families():
        for n, (argv, code, lines, facts) in enumerate(make()):
            yield {
                "name": f"{family}-{n}",
                "family": family,
                "argv": argv,
                "exit": code,
                "raw": "".join(line + "\n" for line in lines),
                "facts": facts,
            }


if __name__ == "__main__":
    rows = evaluate(list(cases()))
    print(json.dumps({"totals": totals(rows), "rows": rows}, indent=1))
