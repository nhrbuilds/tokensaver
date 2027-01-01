"""Codex structured patches. Offline by default. Only --run uses model quota."""

import argparse
import json
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY
import create_sessions as create
import edits
import new_edits

CHECKS = {
    "reservation": (
        "check.js",
        ("node", "check.js"),
        """const { available } = require('./stock');
const { allocate } = require('./allocation');
const { reserve } = require('./warehouse');
const stock = {onHand:9,reserved:5};
const good = available(stock) === 4 && allocate(stock,6).backordered === 2 &&
  reserve(stock,6).reserved === 9 && stock.onHand === 9;
console.log(good ? "PASS" : "FAIL");
""",
    ),
    "room_nights": (
        "check.py",
        ("python3", "-B", "check.py"),
        """from datetime import date
from availability import can_book
from occupancy import occupied
from invoice import room_total
a, b, c = [date(2026,1,i) for i in (1, 2, 3)]
ok = can_book([(a,b)],b,c) and occupied([(a,b)],b)==0 and room_total(a,b,500)==3000
print("PASS" if ok else "FAIL")
""",
    ),
    "catalog_links": (
        "check.php",
        ("php", "-n", "check.php"),
        """<?php
require_once "Product.php";
require_once "Search.php";
require_once "Details.php";
$ok = productPath("a b") === "/products/a%20b" &&
    searchLink("x y","0") === "/search?q=x%20y&brand=0" &&
    sectionLink("item","a b") === "/products/item#a%20b";
echo $ok ? "PASS" : "FAIL";
""",
    ),
}


def project(source):
    test, runtime, body = CHECKS[source.name]
    originals = {e.filename: e.source for e in source.edits}
    fixed = {e.filename: e.source.replace(e.before, e.after, 1) for e in source.edits}
    task = (
        source.goal + " Change only " + ", ".join(originals) + ".",
        (
            f"Also create {test}, a standalone regression test using only standard libraries. "
            "Exercise the public behavior of all three modules and detect each original bug even when the other two are fixed. "
            "Use real calls, never inspect source text. Print just PASS on success or FAIL on an incorrect result. Exit normally in either case."
        ),
    )
    return create.Case(
        source.name, task, originals, {test: body}, fixed, runtime, source.test
    )


def check_script(root, case, expected):
    try:
        p = subprocess.run(
            edits._sandbox_command(root, case.runtime),
            stdin=subprocess.DEVNULL,
            capture_output=True,
            check=False,
            timeout=8,
        )
    except subprocess.TimeoutExpired:
        return False
    return p.returncode == 0 and p.stdout.strip() == expected


def combined_trial(binary, source, prepared, live):
    case = project(source)
    checks = {}

    def grade(root, case):
        with tempfile.TemporaryDirectory() as tmp:
            modules = Path(tmp)
            for name in case.sources:
                (modules / name).write_bytes((root / name).read_bytes())
            checks["behavior"] = edits.verify(modules, source)
            checks["new_test"] = check_script(root, case, b"PASS")
            test = next(iter(case.create))
            (modules / test).write_bytes((root / test).read_bytes())
            checks["detected"] = []
            for name, original in case.sources.items():
                (modules / name).write_text(original)
                checks["detected"].append(check_script(modules, case, b"FAIL"))
                (modules / name).write_bytes((root / name).read_bytes())
            return checks["behavior"] and checks["new_test"] and all(checks["detected"])

    row = create.trial(
        binary, case, "codex", prepared, live, structured=prepared, grader=grade
    )
    return {**row, "checks": checks}


def recorded():
    return json.loads(Path(__file__).with_suffix(".json").read_text())


def validate_checks(row):
    """Whole-change correctness requires both working code and a useful test."""
    checks = row["checks"]
    if checks == {}:
        if row["passed"] or row["failure"] in (None, "behavior"):
            raise ValueError("missing behavior checks")
        return
    if (
        set(checks) != {"behavior", "new_test", "detected"}
        or type(checks["detected"]) is not list
        or len(checks["detected"]) != 3
        or any(
            type(v) is not bool
            for v in [checks["behavior"], checks["new_test"], *checks["detected"]]
        )
    ):
        raise ValueError("invalid behavior checks")
    passed = checks["behavior"] and checks["new_test"] and all(checks["detected"])
    if row["passed"] is not passed or row["failure"] != (
        None if passed else "behavior"
    ):
        raise ValueError("inconsistent test outcomes")


def report(data):
    original = [r for r in create.recorded()["low"]["native"] if r["agent"] == "codex"]
    mixed = tuple(project(c) for c in new_edits.CASES)
    both = create.CASES + mixed
    if set(data) != {"native", "initial", "roles", "review"}:
        raise ValueError("unexpected study arms")
    originals = {c.name for c in create.CASES}
    if any(r["case"] in originals for r in data["review"]):
        raise ValueError("expected multi-part tasks only")
    groups = {
        "native": original + data["native"],
        "initial": data["initial"],
        "roles": data["roles"],
        # The final instruction affects only prompts with multiple tasks.
        "review": [r for r in data["roles"] if r["case"] in originals] + data["review"],
    }
    mixed_names = {c.name for c in mixed}
    for arm, rows in groups.items():
        for r in rows:
            if r.get("format") != (None if arm == "native" else "structured"):
                raise ValueError("unexpected response format")
            if r["case"] in mixed_names:
                validate_checks(r)
            elif "checks" in r:
                raise ValueError("unexpected test results")
    results = {}
    for label, cases in (
        ("all", both),
        ("original", create.CASES),
        ("combined", mixed),
    ):
        names = {c.name for c in cases}
        selected = (
            groups
            if label == "all"
            else {
                arm: [r for r in rows if r["case"] in names]
                for arm, rows in groups.items()
            }
        )
        scores = create.compare(
            selected,
            ("codex",),
            "low",
            cases=cases,
            arms=("initial", "roles", "review"),
        )
        results[label] = {arm: v["codex"] for arm, v in scores.items()}
    return results


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    action = p.add_mutually_exclusive_group()
    action.add_argument("--run", choices=("original", "combined"))
    action.add_argument("--recorded", action="store_true")
    p.add_argument(
        "--prepared-only",
        action="store_true",
        help="skip native edits with --run combined",
    )
    args = p.parse_args()
    if args.prepared_only and args.run != "combined":
        p.error("--prepared-only requires --run combined")
    if args.recorded:
        print(json.dumps(report(recorded()), indent=2))
        return
    binary = args.binary.resolve(strict=True)
    if args.run != "combined":
        for case in create.CASES:
            print(
                json.dumps(
                    create.trial(
                        binary, case, "codex", True, bool(args.run), structured=True
                    )
                ),
                flush=True,
            )
    if args.run != "original":
        for i, source in enumerate(new_edits.CASES):
            first = bool(i % 2)
            for prepared in (
                (first, not first) if args.run and not args.prepared_only else (True,)
            ):
                print(
                    json.dumps(
                        combined_trial(binary, source, prepared, bool(args.run))
                    ),
                    flush=True,
                )


if __name__ == "__main__":
    main()
