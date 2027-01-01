import hashlib
import json
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

import column_replay as columns
import column_sessions
import search_replay


class ColumnReplay(unittest.TestCase):
    def test_expected(self):
        view, count = columns.expected("x", "xx😀aaa...aa\r\nno\naa".encode(), "aa", 1)
        self.assertEqual(count, 4)
        self.assertEqual(
            view.split("\n")[1:],
            ["L1 B3-10/14: 😀aaa.", "L1 B12-14/14: .aa", "L3 B1-2/2: aa", ""],
        )
        with self.assertRaises(ValueError):
            columns.expected("x", b"abc", "aa", 1)

    def test_pages(self):
        server = Mock()
        server.call.side_effect = ["page:1\nabc\n", "page end\ndef\n"]
        self.assertEqual(columns.pages(server, {}, len), ("abc\ndef\n", 24, 2))
        server.call.side_effect = ["page:1\nabc\n", "page:1\ndef\n"]
        with self.assertRaises(ValueError):
            columns.pages(server, {}, len)

    def test_aggregate(self):
        def read(name):
            return json.loads(Path(__file__).with_name(name).read_text())

        d = read("column-replay.json")
        rows = d["rows"]
        self.assertEqual(len({(r["path"], r["pattern"]) for r in rows}), len(rows))
        self.assertEqual(d["bundles"], search_replay.summary(rows, "rg"))
        self.assertEqual(d["locations"], search_replay.summary(rows, "locations"))
        mixed = read("search-replay.json")["rows"]
        js = {r["pattern"]: r for r in mixed if r["path"] == "node_modules"}
        self.assertEqual([q["pattern"] for q in d["queries"]], list(js))
        for q in d["queries"]:
            term = q["pattern"]
            self.assertEqual(q["rg"], js[term]["rg"])
            cost = sum(r["tokensaver"] for r in rows if r["pattern"] == term)
            self.assertEqual(q["mixed"], q["discovery"] + q["regular"] + cost)
            js[term]["tokensaver"] = q["mixed"]
        self.assertEqual(d["mixed"], search_replay.summary(mixed, "rg"))

    def test_session_fixture(self):
        raw, answer = column_sessions.fixture()
        view, hits = columns.expected(
            "bundle.js",
            raw.encode(),
            column_sessions.REQUEST["match"],
            column_sessions.REQUEST["context"],
        )
        self.assertEqual(hits, 4)
        self.assertEqual(len(answer.split("|")), 4)
        for field in answer.split("|"):
            name, timeout = field.split(":")
            self.assertIn(f'register("shipment","{name}",{{timeout:{timeout},', view)

    def test_all_attempts_retained(self):
        raw, _ = column_sessions.fixture()
        rows = json.loads(Path(__file__).with_name("column-sessions.json").read_text())
        self.assertEqual(len(rows), 11)
        for row in rows:
            self.assertEqual(row["fixture"], hashlib.sha256(raw.encode()).hexdigest())
            if "stopped" in row:
                self.assertFalse(row["passed"])
                self.assertIsNone(row["credits"])
            else:
                self.assertGreater(row["credits"], 0)
                if "field_checks" in row:
                    self.assertEqual(row["passed"], all(row["field_checks"]))
        self.assertEqual(sum("stopped" in r for r in rows), 3)
        for row in rows:
            if "operations" in row:
                self.assertEqual(len(row["operations"]), row["local_calls"])
        self.assertEqual(rows[-1]["attempt"], "error guidance only")
        self.assertEqual(rows[-1]["errors"], 0)
        self.assertFalse(rows[-1]["passed"])
        for model in column_sessions.kiro.MODELS:
            self.assertEqual(
                {r["mode"] for r in rows if r["model"] == model},
                {"native", "mcp", "reader"},
            )

    def test_bounded_retry(self):
        with (
            tempfile.TemporaryDirectory() as root,
            patch("column_sessions.subprocess.Popen") as popen,
        ):
            folder = Path(root) / "home" / ".tokensaver" / "analytics"
            folder.mkdir(parents=True)
            (folder / "day.jsonl").write_bytes(b'{"e":true}\n' * 3 + b'{"e"')
            process = popen.return_value.__enter__.return_value
            process.communicate.side_effect = [
                subprocess.TimeoutExpired([], 1),
                (None, None),
            ]
            process.poll.return_value = None
            with self.assertRaisesRegex(column_sessions.RetryLimit, "tool errors"):
                column_sessions.guarded_chat(
                    ["kiro-cli", "chat"],
                    cwd=Path(root) / "project",
                    stdin=None,
                    text=True,
                    capture_output=True,
                    timeout=30,
                    check=False,
                )
            process.kill.assert_called_once()
