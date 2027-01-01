import json
import tempfile
import unittest
from pathlib import Path

import path_replay as paths
import path_sessions


class PathReplayTests(unittest.TestCase):
    def test_preview_and_continuation(self):
        raw = "src/a\nsrc/b\nsrc/b\nsrc/c\n"
        status = "exit 0; showing 2 of 4 paths, append --paths-after 2 for the rest\n"
        reply = status + paths.HEADER + "src/ a b\n… tokensaver recall 012345abcdef"

        def recall(args):
            if len(args) == 2:
                return raw
            self.assertEqual(args, ["recall", "012345abcdef", "--paths-after", "2"])
            return paths.HEADER + "src/ b c\n"

        self.assertIsNotNone(paths.verify(raw, reply, recall))
        for invalid in (
            reply.replace("of 4", "of 3"),
            reply.replace("after 2", "after 1"),
            reply.replace("a b", "b a"),
            reply.replace("a b", "a "),
            reply[:-1],
        ):
            with self.assertRaises(ValueError):
                paths.verify(raw, invalid, recall)
        with self.assertRaises(ValueError):
            paths.verify(raw, reply, lambda _: "src/c\n")

    def test_totals(self):
        saved = json.loads(Path(__file__).with_name("path-replay.json").read_text())
        self.assertEqual(paths.report(saved["rows"]), saved)
        with self.assertRaises(ValueError):
            paths.report(saved["rows"][:-1])
        bad = saved["rows"]
        bad[-1]["continuation"] = 0
        with self.assertRaises(ValueError):
            paths.report(bad)

    def test_live_sample(self):
        saved = json.loads(Path(__file__).with_name("path-sessions.json").read_text())
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            expected = path_sessions.fixture(root)
            self.assertEqual(len(expected.split("|")), 5)
            self.assertEqual(len(list(root.rglob("*.ts"))), 181)
            self.assertEqual(
                {r["fixture"] for r in saved}, {path_sessions.repairs.digest(root)}
            )
        self.assertEqual(len(saved), 6)
        self.assertEqual(
            len({(r["agent"], r["grouped"], r.get("selected", False)) for r in saved}),
            6,
        )
        for row in saved:
            self.assertEqual(row["input"] + row["output"], row["total"])
            self.assertLessEqual(row["cache_read"], row["input"])
