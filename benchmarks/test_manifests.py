import json
import unittest
from pathlib import Path

import manifest_questions as manifests


class ManifestChecks(unittest.TestCase):
    def test_values_and_task(self):
        header = 'Selected JSON pointers in "package.json"\n> '
        values = '{"/version":"2.3.1","/engines/node":">=20"}'
        draft = header + values + "\n\nTask\n" + manifests.TASK + "\n"
        self.assertTrue(manifests.check(draft, "2.3.1", ">=20"))
        for wrong in (
            draft.replace("2.3.1", "2.3.2"),
            draft.replace("/version", "/other"),
            draft.replace("package.json?", "package.json"),
            draft.replace(values, '{"/version":"2.3.1"}'),
        ):
            self.assertFalse(manifests.check(wrong, "2.3.1", ">=20"))

    def test_replays(self):
        results = json.loads(
            Path(__file__).with_name("lookup-results.json").read_text()
        )
        old = results["json-base"]
        after = results["json-compact"]
        self.assertEqual(old["corpus"], after["corpus"])
        self.assertEqual(old["questions"], after["correct"])
        self.assertEqual(after["correct_smaller"], 123)
        self.assertEqual(after["fallbacks"], {})
        self.assertEqual(results["go-plain"]["sha256"], results["go-linked"]["sha256"])
        for key in ("go-plain", "go-linked", "sdk-plain"):
            report = results[key]
            self.assertEqual(
                report["queries"], report["correct"] + sum(report["refusals"].values())
            )
            self.assertLessEqual(report["saved_90"], report["smaller_correct"])

    def test_lookup_pairs(self):
        records = json.loads(
            Path(__file__).with_name("lookup_sessions.json").read_text()
        )
        self.assertEqual(len(records), 6)
        for key in ("abi", "manifest", "compatibility"):
            a, b = sorted(
                (r for r in records if r["case"] == key), key=lambda row: row["enabled"]
            )
            self.assertFalse(a["enabled"])
            self.assertTrue(b["enabled"])
            for k in ("fixture", "agent", "effort", "model"):
                self.assertEqual(a.get(k), b.get(k))
            for row in [a, b]:
                self.assertTrue(row["passed"])
                self.assertNotIn("answer", row)
                n = row["input"] + row["output"]
                if row["agent"] == "opencode":
                    self.assertTrue(row["model"].endswith("-free"))
                    self.assertEqual(row["usd"], 0)
                    n += row["reasoning"]
                self.assertEqual(n, row["total"])
            self.assertFalse(b["tools"])
            self.assertLess(b["total"], a["total"])
