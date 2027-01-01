import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import selection_replay as replay
import selection_sessions as live


class SelectionReplayTests(unittest.TestCase):
    def test_order_and_union(self):
        text = "package x\n// café\n\nfunc first(){}\n\nfunc second(){}"
        data = text.encode()
        mid = data.index(b"func second")
        start = data.index(b"func first")
        targets = {
            ("f.go", "second"): [(mid, len(data))],
            ("f.go", "first"): [(start, mid - 2)],
        }
        self.assertEqual(list(replay.cases(targets)), [("f.go", ["first", "second"])])
        index = replay.scope_replay.index({"f.go": text}, targets)
        oracle, blocks = replay.expected(
            "f.go", ["second", "first"], index["f.go"], text
        )
        self.assertEqual(
            oracle,
            '"f.go"\nL1-4\n'
            + text.split("\n\nfunc second")[0]
            + "\nL6-6 (no final LF)\nfunc second(){}\n",
        )
        self.assertEqual(len(blocks), 2)

    def test_paging_refusals_and_incomplete_evidence(self):
        text = "package x\nfunc aa(){}\nfunc bb(){}\n"
        targets = {("f.go", "aa"): [(10, 21)], ("f.go", "bb"): [(22, 33)]}
        oracle = '"f.go"\nL1-3\n' + text

        def response(part, failed=False):
            return {
                "result": {
                    "isError": failed,
                    "content": [{"type": "text", "text": part}],
                }
            }

        def run(replies):
            with (
                patch.object(replay.view_replay, "MCPServer") as mock,
                patch.object(
                    replay.subprocess,
                    "check_output",
                    side_effect=[b"2:func aa(){}\n3:func bb(){}\n", text.encode()],
                ),
            ):
                server = mock.return_value
                server.request.side_effect = replies
                return replay.replay(None, None, None, {"f.go": text}, targets)

        first = response("page:7:cursor\n" + oracle[:7])
        report = run([first, response("page end\n" + oracle[7:])])
        self.assertEqual(report["stats"]["calls"], 2)
        self.assertEqual(report["stats"]["verified"], 1)
        with self.assertRaisesRegex(ValueError, "incomplete selection"):
            run([first, response("page end\n" + oracle[8:])])
        with self.assertRaisesRegex(ValueError, "missing page end"):
            run([first, response(oracle[7:])])
        refused = run([first, response("budget", True)])
        self.assertEqual(refused["refusals"], [["f.go", "aa", "bb"]])
        self.assertLess(refused["comparisons"]["full"]["reduction_percent"], 0)

    def test_costs_and_report(self):
        with self.assertRaises(ValueError):
            replay.costs([0], [1])
        r = replay.costs([100, 1], [10, 2])
        self.assertEqual((r["smaller"], r["saved_90"]), (1, 1))
        self.assertEqual(r["reduction_percent"], 88.12)
        result = json.loads(
            Path(__file__).with_name("selection-replay.json").read_text()
        )
        self.assertEqual(result["revision"], replay.src.REV)
        stats = result["stats"]
        self.assertEqual(stats["requests"], 618)
        self.assertEqual(stats["verified"], stats["requests"])
        self.assertGreaterEqual(stats["calls"], stats["requests"] + stats["paged"])
        for row in result["comparisons"].values():
            self.assertAlmostEqual(
                row["reduction_percent"],
                100 * (1 - row["returned"] / row["original"]),
                places=2,
            )

    def test_offline_sessions_never_call_a_provider(self):
        with (
            tempfile.TemporaryDirectory() as tmp,
            patch.object(live, "fixture", return_value=b"sample"),
            patch.object(live.standalone, "call", side_effect=AssertionError),
            patch.object(live.standalone, "run_client", side_effect=AssertionError),
            patch.object(live.kiro, "invoke", side_effect=AssertionError),
            patch.object(live.kiro, "configuration"),
            patch.object(live.subprocess, "check_output", return_value="ReadAt( Seek("),
        ):
            for client in live.CLIENTS:
                for prepared in (True, False):
                    row = live.trial(
                        Path(tmp) / "binary", client, "reader.go", prepared, False
                    )
                    self.assertNotIn("passed", row)
        with self.assertRaises(ValueError):
            live.trial(None, "wrong", "reader.go", True, True)

    def test_live_summary_preserves_losses_and_units(self):
        rows = json.loads(
            Path(__file__).with_name("selection-sessions.json").read_text()
        )
        summary = live.summarize(rows)
        self.assertEqual(summary["codex"]["regressions"], list(live.CASES))
        self.assertEqual(summary["codex"]["with_native_retry_usage"], 38904)
        self.assertEqual(summary["codex"]["with_native_retry_saved_percent"], -43.89)
        self.assertEqual(summary["kimi-k3"]["with_native_retry_saved_percent"], -26.32)
        for client in live.CLIENTS:
            self.assertEqual(summary[client]["passed_and_saved_90"], 0)
            unit = "credits" if client in live.kiro.MODELS else "total"
            self.assertEqual(summary[client]["unit"], unit)
            for mode in ("native", "reader"):
                usage = sum(
                    r[unit] for r in rows if r["mode"] == mode and r["client"] == client
                )
                self.assertEqual(usage, summary[client][mode]["usage"])
        with self.assertRaises(ValueError):
            live.summarize(rows[:-1])
        with self.assertRaises(ValueError):
            live.summarize([*rows, rows[0]])
        rows[0]["total"] += 1
        with self.assertRaises(ValueError):
            live.summarize(rows)
