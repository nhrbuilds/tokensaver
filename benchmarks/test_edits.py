import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import edits
import repairs
import session_summary


def recorded(name):
    return json.loads(Path(edits.__file__).with_name(name + ".json").read_text())


class EditTests(unittest.TestCase):
    def test_migration(self):
        rows = recorded("edits-migration") + recorded("edits-migration-repeat")
        self.assertEqual([r["enabled"] for r in rows], [False, True, True])
        self.assertEqual(len({r["fixture"] for r in rows}), 1)
        self.assertEqual([r["total"] for r in rows], [36412, 22640, 8062])
        for r in rows:
            self.assertEqual(r["case"], edits.MIGRATION.name)
            self.assertEqual(r["model"], repairs.FREE)
            self.assertEqual(r["usd"], 0)
            self.assertEqual(r["input"] + r["output"] + r["reasoning"], r["total"])
            self.assertTrue(r["applied"] and r["passed"])

    def test_free_only(self):
        with patch("repairs.FREE", "opencode/paid"), self.assertRaises(ValueError):
            edits.check_catalog()
        with (
            patch(
                "edits.subprocess.check_output", return_value="opencode/other-free\n"
            ),
            self.assertRaises(ValueError),
        ):
            edits.check_catalog()

    def test_unexpected_files(self):
        case = edits.CASES[0]
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for target in case.edits:
                (root / target.filename).write_text(target.source)
            self.assertTrue(edits.expected_files(root, case))
            (root / "extra").write_text("extra")
            self.assertFalse(edits.expected_files(root, case))

    def test_recorded_edits(self):
        rows = recorded("edits")
        sample = session_summary.pairs(rows, "case", len(edits.CASES))
        report = session_summary.summarize(sample)
        self.assertEqual(report["tokens"], [191421, 62207])
        self.assertEqual(report["passed"], [4, 4])
        self.assertEqual(report["tool_calls"], [13, 1])
        for case in edits.CASES:
            pair = [r for r in rows if r["case"] == case.name]
            self.assertEqual([r["enabled"] for r in pair], [case.first, not case.first])
            self.assertTrue(
                all(r["agent"] == case.agent and r["applied"] for r in pair)
            )

    def test_opencode_edits(self):
        original = recorded("edits-opencode")
        repeat = recorded("edits-reuse")
        for r in original + repeat:
            self.assertEqual(r["total"], r["input"] + r["output"] + r["reasoning"])
            self.assertEqual(r["usd"], 0)
            self.assertEqual(r["model"], repairs.FREE)
            self.assertTrue(r["passed"] and r["applied"])
        self.assertEqual(sum(r["total"] for r in original if not r["enabled"]), 84799)
        self.assertEqual(sum(r["total"] for r in original if r["enabled"]), 37094)
        self.assertEqual(sum(r["total"] for r in repeat), 21399)
        self.assertTrue(all(not r["tools"] for r in repeat))
        for case in edits.CASES:
            attempts = [r for r in original + repeat if r["case"] == case.name]
            self.assertEqual(
                [r["enabled"] for r in attempts], [case.first, not case.first, True]
            )
            self.assertEqual(len({r["fixture"] for r in attempts}), 1)
