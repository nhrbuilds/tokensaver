"""Check cross-file evidence and paired sessions without invoking model clients."""

import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock

import paired_files as replay
import paired_sessions as live
import repairs
import tiktoken
import view_replay


class PairedEvidence(unittest.TestCase):
    def test_independent_source_checks(self):
        pair = (("a.py", "run"), ("b.py", "emit"))
        data = {
            "a.py": "def run():\n    pass\n# emit\n",
            "b.py": "def emit():\n    run()\n",
        }
        spans = {
            pair[0]: [(1, "def run():\n    pass")],
            pair[1]: [(1, "def emit():\n    run()")],
        }
        draft = (
            '\nFile "a.py" (excerpt)\n```L1-3\ndef run():\n    pass\n# emit\n```\n'
            '\nFile "b.py" (excerpt)\n```L1-2\ndef emit():\n    run()\n```\n'
        )
        self.assertTrue(replay.complete(draft, pair, data, spans))
        for changed in (
            draft.replace("L1-3", "L1-2").replace("# emit\n", ""),
            draft.replace("    pass", "    fail"),
            draft.replace("L1-2", "L1-1").replace("    run()\n", ""),
            draft.replace("b.py", "a.py"),
            draft.replace("L1-3", "L2-4"),
        ):
            self.assertFalse(replay.complete(changed, pair, data, spans))

    def test_retry_cost_and_partial_failure(self):
        enc = tiktoken.get_encoding("o200k_base")
        args = {"op": "brief", "task": "Explain a.go"}
        parts = ["page:one\nalpha\n", "page end\nβ"]

        def response(text, error=False):
            return {
                "result": {
                    "isError": error,
                    "content": [{"type": "text", "text": text}],
                }
            }

        server = Mock()
        server.request.side_effect = [response(p) for p in parts]
        body, charge, calls = replay.retry_pages(server, args, enc)
        self.assertEqual((body, calls), ("alpha\nβ", 2))
        expected = sum(
            sum(view_replay.token_counts(dict(args, since=tag), part, enc).values())
            for tag, part in zip(("page", "page:one"), parts, strict=True)
        )
        self.assertEqual(charge, expected)
        for simple in ("small result", "page end\nsmall result"):
            server.request.side_effect = [response(simple)]
            body, charge, calls = replay.retry_pages(server, args, enc)
            self.assertEqual((body, calls), ("small result", 1))
        server.request.side_effect = [response(parts[0]), response("stale", True)]
        body, charge, calls = replay.retry_pages(server, args, enc)
        self.assertIsNone(body)
        self.assertGreater(charge, 0)
        self.assertEqual(calls, 2)

    def test_corpus(self):
        results = json.loads(Path(__file__).with_name("paired-files.json").read_text())
        for language in ("go", "python_stdlib"):
            old = results["before"][language]
            new = results["after"][language]
            self.assertEqual(old["corpus"], new["corpus"])
            self.assertEqual(old["original"], new["original"])
            for result in (old, new):
                self.assertEqual(result["questions"], 200)
                arms = [result, result["mcp"]]
                if "with_page_retries" in result:
                    arms.append(result["with_page_retries"])
                for arm in arms:
                    self.assertEqual(arm["original"], result["original"])
                    self.assertEqual(
                        arm["complete"] + sum(arm["failures"].values()), 200
                    )
                    self.assertLessEqual(arm["saved_90"], arm["smaller"])
                    self.assertLessEqual(arm["smaller"], arm["complete"])
                    self.assertEqual(
                        arm["saved_percent"],
                        round(100 * (1 - arm["returned"] / arm["original"]), 2),
                    )
                    self.assertNotIn("incomplete", arm["failures"])
            paged = new["with_page_retries"]
            self.assertEqual(paged["failures"], new["failures"])
            self.assertGreaterEqual(
                paged["extra_calls"], 2 * new["mcp"]["failures"]["budget"]
            )
            self.assertLess(paged["returned"], new["mcp"]["returned"])
            for a, b in ((old, new), (old["mcp"], new["mcp"])):
                self.assertLess(b["returned"], a["returned"])
                self.assertGreater(b["complete"], a["complete"])

    def test_sessions(self):
        rows = json.loads(Path(__file__).with_name("paired-sessions.json").read_text())
        self.assertEqual(len(rows), len(live.CASES) * 2)
        for i in range(len(live.CASES)):
            with tempfile.TemporaryDirectory() as tmp:
                client, task, _ = live.fixture(Path(tmp), i)
                digest = repairs.digest(Path(tmp))
            pair = [r for r in rows if r["case"] == i]
            self.assertEqual([r["prepared"] for r in pair], [i == 1, i == 0])
            for r in pair:
                self.assertEqual(
                    (r["agent"], r["model"], r["effort"], r["fixture"]),
                    (client, repairs.MODELS[client], "low", digest),
                )
                self.assertEqual(r["total"], r["input"] + r["output"])
                self.assertTrue(0 <= r["cache_read"] <= r["input"])
                self.assertTrue(r["passed"])
                if r["prepared"]:
                    self.assertEqual(r["tools"], [])
                else:
                    self.assertEqual(r["prompt_bytes"], len(task.encode()))
