import json
import unittest
from pathlib import Path

import holdout


class CheckerTests(unittest.TestCase):
    def test_number_inside_a_name_is_not_the_number(self):
        fact = holdout.near(1, "tax.ts", holdout.number(88))
        self.assertEqual([], holdout.missing("tax.ts(88,3): bad", [fact]))
        self.assertEqual(1, len(holdout.missing("tax.ts(,3): 'Order88'", [fact])))

    def test_facts_must_belong_to_the_same_record(self):
        view = "a.ts(10,1): 'A'\nb.ts(20,1): 'B'\n"
        swapped = "a.ts(20,1): 'A'\nb.ts(10,1): 'B'\n"
        facts = [
            holdout.near(1, "a.ts", holdout.number(10)),
            holdout.near(1, "b.ts", holdout.number(20)),
        ]
        self.assertEqual([], holdout.missing(view, facts))
        self.assertEqual(2, len(holdout.missing(swapped, facts)))

    def test_each_record_needs_its_own_label(self):
        view = "err `x`\n  label here\n" + "filler\n" * 8 + "err `y`\n"
        facts = [holdout.near(3, f"`{n}`", "label here") for n in "xy"]
        self.assertEqual(1, len(holdout.missing(view, facts)))

    def test_next_record_cannot_supply_a_lost_label(self):
        # The reduced cargo view gives each error four lines.
        def block(n, labels):
            return [
                f"  error[E0502]: cannot borrow `ledger_{n}` as mutable",
                f"    --> src/ledger{n}.rs:{n}:5",
                *[f"      {x} borrow occurs here" for x in labels],
            ]

        both = ("immutable", "mutable")
        facts = [
            holdout.near(8, f"`ledger_{n}`", f"{x} borrow occurs here")
            for n in (0, 1)
            for x in both
        ]
        whole = "\n".join(block(0, both) + block(1, both))
        self.assertEqual([], holdout.missing(whole, facts))
        cut = "\n".join(block(0, ()) + block(1, both))
        self.assertEqual(2, len(holdout.missing(cut, facts)))

    def test_recorded_facts_have_not_changed(self):
        record = json.loads(Path(__file__).with_name("holdout.json").read_text())
        now = {c["name"]: holdout.facts_digest(c["facts"]) for c in holdout.cases()}
        self.assertEqual({r["name"]: r["facts_sha256"] for r in record["rows"]}, now)

    def test_every_case_holds_in_its_own_raw_text(self):
        for case in holdout.cases():
            with self.subTest(case["name"]):
                raw = holdout.baseline(case)
                self.assertEqual([], holdout.missing(raw, case["facts"]))


if __name__ == "__main__":
    unittest.main()
