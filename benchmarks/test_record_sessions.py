import hashlib
import json
import unittest
from pathlib import Path

import except_replay
import pack_replay
import record_sessions as records

HERE = Path(__file__).parent


def data(name):
    return json.loads((HERE / (name + ".json")).read_text())


class TestRecordedViews(unittest.TestCase):
    def test_packing(self):
        old = data("pack-replay")
        new = data("pack-replay-v2")
        rows = new["cases"]
        for a, b in zip(old["cases"], rows, strict=True):
            for field in ("file", "sha256", "original", "native"):
                self.assertEqual(a[field], b[field])
            self.assertLessEqual(b["packed"], a["packed"])
            self.assertLessEqual(b["calls"], a["calls"])
            self.assertIsNone(b["refusal"])
        self.assertEqual(sum(r["calls"] for r in rows), 30)
        for key, source, target in (
            ("cli_output", "original", "packed"),
            ("mcp_with_fallback", "native", "mcp"),
        ):
            self.assertEqual(
                new[key],
                pack_replay.score([r[source] for r in rows], [r[target] for r in rows]),
            )

    def test_exclusions(self):
        score = data("except-replay")
        self.assertEqual(except_replay.report(score["cases"]), score)
        self.assertEqual(score["output"]["saved_90"], 24)
        self.assertLess(score["mcp_vs_rg"]["saved_percent"], 0)
        name, text, pattern = next(except_replay.cases())
        with self.assertRaises(ValueError):
            except_replay.verify(name, text, pattern, "incomplete")

    def test_sessions(self):
        saved = data("record-sessions")
        raw, expected = records.fixture()
        fields = len(expected.split("|"))
        self.assertEqual(fields, 6)
        self.assertEqual(len(expected), len(expected.strip()))
        for stage, modes in (
            ("original", records.ORIGINAL),
            ("followup", records.FOLLOWUP),
            ("concise", ("except-mcp",)),
        ):
            rows = saved[stage]
            self.assertEqual(len(rows), len(records.CLIENTS) * len(modes))
            self.assertEqual(
                {(r["client"], r["mode"]) for r in rows},
                {(c, m) for c in records.CLIENTS for m in modes},
            )
            for r in rows:
                self.assertEqual(r["fixture"], hashlib.sha256(raw.encode()).hexdigest())
                self.assertEqual(r["raw_bytes"], len(raw.encode()))
                self.assertIs(type(r["passed"]), bool)
                if r["client"] in records.kiro.MODELS:
                    records.kiro.check_usage(r)
                else:
                    self.assertEqual(r["total"], r["input"] + r["output"])
                    self.assertLessEqual(r["cache_read"], r["input"])
                if r["mode"].endswith("reader"):
                    self.assertEqual(r["tools"], [])
                if stage == "concise":
                    self.assertEqual(len(r["field_checks"]), fields)
                    self.assertEqual(
                        r["passed"],
                        all(r["field_checks"]) and r["answer_fields"] == fields,
                    )
        for r in saved["followup"]:
            if r["mode"] == "except-reader":
                self.assertTrue(r["passed"])
