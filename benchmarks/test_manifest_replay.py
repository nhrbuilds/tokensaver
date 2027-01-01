"""Check field evidence, rejection accounting and synthetic session records."""

import json
import tempfile
import unittest
from pathlib import Path

import manifest_replay as replay
import repairs
import settings_sessions as sessions


class ManifestReplayTests(unittest.TestCase):
    def test_check(self):
        self.assertEqual(replay.pointer(("a/~", 0, "")), "/a~1~0/0/")
        replay.check(
            "json", '{"x":true}', ("x",), True, 'Data only. "settings.json"\n> true\n'
        )
        with self.assertRaises(ValueError):
            replay.check(
                "json", '{"x":true}', ("x",), True, 'Data only. "settings.json"\n> 1\n'
            )
        yaml = "a:\n  n: 1\nb:\n  n: 1\n"
        good = 'Data only. "settings.yaml":2-2\n>   n: 1\n'
        replay.check("yaml", yaml, ("a", "n"), (2, 2), good)
        for bad in (
            good.replace("2-2", "4-4"),
            good.replace("n: 1", "n: 2"),
            good + "garbage",
        ):
            with self.assertRaises(ValueError):
                replay.check("yaml", yaml, ("a", "n"), (2, 2), bad)
        toml = "[a]\nx=1\ny=2\n"
        evidence = 'Data only. "settings.toml":1-1\n> [a]\nL3-3\n> y=2\n'
        replay.check("toml", toml, ("a", "y"), 2, evidence)
        with self.assertRaises(ValueError):
            replay.check("toml", toml, ("a", "y"), 1, evidence)

    def test_totals(self):
        report = replay.report(
            [(100, 10, True), (20, 40, False)], ["first", "second"], 1
        )
        self.assertEqual(
            (report["baseline"], report["prepared"], report["saved"]), (120, 50, 58.33)
        )
        self.assertEqual(
            (report["verified"], report["refused"], report["reached_90"]), (1, 1, 1)
        )
        records = json.loads(
            Path(__file__).with_name("manifest-replay.json").read_text()
        )
        for r in records.values():
            self.assertEqual(r["verified"] + r["refused"], r["files"])
            self.assertEqual(
                r["saved"], round(100 * (1 - r["prepared"] / r["baseline"]), 2)
            )
            self.assertLessEqual(r["reached_90"], r["smaller"])
            self.assertLessEqual(r["smaller"], r["verified"])

    def test_sessions(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            sessions.fixture(root)
            digest = repairs.digest(root)
        rows = json.loads(
            Path(__file__).with_name("settings-sessions.json").read_text()
        )
        self.assertCountEqual(
            [(r["agent"], r["prepared"]) for r in rows],
            [(a, p) for a in ("claude", "codex") for p in (True, False)],
        )
        for row in rows:
            self.assertEqual(row["fixture"], digest)
            self.assertEqual(row["model"], repairs.MODELS[row["agent"]])
            self.assertTrue(row["passed"])
            self.assertEqual(row["total"], row["input"] + row["output"])
            self.assertLessEqual(row["cache_read"], row["input"])
