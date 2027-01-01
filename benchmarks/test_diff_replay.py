"""Offline checks for Git patch replay and live client accounting."""

import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock

import diff_replay as replay
import diff_sessions as sessions
import tiktoken


class DiffReplayTests(unittest.TestCase):
    def test_reference_hunks(self):
        patch = (
            b"diff --git a/x b/x\n--- a/x\n+++ b/x\n"
            b"@@ -3 +3 @@\n-a\n+b\n"
            b"@@ -90 +90 @@\n-c\n+choice\n"
            b"@@ -100 +100 @@\n-choice\n+d\n"
        )
        term, expected, count = replay.hunk_query(patch, 6)
        self.assertEqual((term, count), ("choice", 3))
        self.assertEqual(
            expected,
            b'"review.diff"\n2/3 hunks matching "choice"\nL6-8\n'
            + patch.split(b"@@")[0]
            + b"L12-17\n"
            + patch[patch.index(b"@@ -90") :],
        )
        self.assertIsNone(
            replay.hunk_query(
                b"diff --git a/x b/x\nold mode 100644\nnew mode 100755\n", 1
            )
        )

    def test_failure_costs(self):
        s = replay.Study()
        server = Mock()
        server.request.side_effect = [
            {"result": {"isError": err, "content": [{"type": "text", "text": text}]}}
            for err, text in [
                (True, "sensitive"),
                (False, "partial"),
                (False, "complete"),
            ]
        ]
        for _ in range(3):
            s.measure(
                server,
                tiktoken.get_encoding("o200k_base"),
                {"op": "select"},
                b"complete",
                500,
                60,
            )
        self.assertEqual(s.failures, {"sensitive": 1, "mismatch": 1})
        self.assertEqual(
            [x - y for x, y in zip(s.whole_cost, s.git_cost, strict=True)],
            [440, 440, 0],
        )
        self.assertEqual(s.report()["exact"], 1)
        self.assertEqual(s.single, 1)

    def test_recorded(self):
        rows = json.loads(Path(__file__).with_name("diff-sessions.json").read_text())
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            sessions.fixture(root)
            digest = sessions.repairs.digest(root)
        self.assertCountEqual(
            [(r["agent"], r["prepared"]) for r in rows],
            [(a, p) for a in ["codex", "claude"] for p in (True, False)],
        )
        for r in rows:
            self.assertEqual(
                (r["model"], r["fixture"]),
                (sessions.repairs.MODELS[r["agent"]], digest),
            )
            self.assertTrue(r["passed"])
            self.assertEqual(r["input"] + r["output"], r["total"])
            self.assertTrue(0 <= r["cache_read"] <= r["input"])
        self.assertEqual(
            [
                sum(r["total"] for r in rows if r["prepared"] == p)
                for p in (False, True)
            ],
            [38249, 7064],
        )
        data = json.loads(Path(__file__).with_name("diff-replay.json").read_text())
        self.assertEqual(
            (data["commits"], data["revision"]), (replay.COUNT - 1, replay.REV)
        )
        for arm in ("changes", "hunks"):
            m = data[arm]
            self.assertEqual(m["paths"], m["exact"] + m["failures"]["sensitive"])
            self.assertLessEqual(m["one_call_exact"], m["exact"])
            self.assertLessEqual(m["vs_whole_patch"]["saved_90"], m["exact"])
