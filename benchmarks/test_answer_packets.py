import json
import unittest
from unittest.mock import patch

import answer_packets as study
import grouped
import repairs


class PacketTests(unittest.TestCase):
    def test_only_one_complete_array(self):
        self.assertEqual(
            grouped.array_answers('["70",null,"next"]', 3), ["70", None, "next"]
        )
        for raw in (
            '["x"]',
            '["one",2]',
            '{"a":"first","b":"second"}',
            '["ok",""]',
            '["a","b"] extra',
            '["a","b",null]',
        ):
            self.assertIsNone(grouped.array_answers(raw, 2))

    def test_independent_prompt_escaping(self):
        suffix = grouped.array_suffix(['a "quoted" call & value', "line\nbreak"])
        self.assertIn('1. "a \\"quoted\\" call \\u0026 value"', suffix)
        self.assertIn('2. "line\\nbreak"', suffix)
        self.assertIn("exactly 2 items", suffix)

    def test_recorded_totals(self):
        data = study.recorded()
        rows = study.report(data)
        packet = rows["claude_packet_combined"]
        self.assertEqual(packet["tokens"], [248807, 13586])
        self.assertEqual(packet["saved_90_and_both_passed"], 6)
        self.assertEqual(packet["passed"], [24, 30])
        self.assertEqual(packet["regressions"], 0)
        self.assertEqual(rows["claude_array"]["regressions"], 1)
        self.assertEqual(rows["codex_array"]["regressions"], 1)
        self.assertEqual(rows["codex_guided"]["questions"], 18)
        for i, row in enumerate(data["packet"]):
            control = [r for r in data["array"] if r["enabled"]][i]
            self.assertEqual(row["prompt_bytes"], control["prompt_bytes"])

    def test_mismatched_or_partial_arms_fail(self):
        for key, value in [
            ("fixture", "changed"),
            ("packet", False),
            ("tools", ["Read"]),
            ("cache_read", -1),
            ("prepared", False),
            ("format_ok", False),
            ("passed", [True]),
            ("unresolved", 1),
        ]:
            data = study.recorded()
            data["packet"][0][key] = value
            with self.assertRaises(ValueError):
                study.report(data)
        data = study.recorded()
        data["array"].pop()
        with self.assertRaises(ValueError):
            study.report(data)

    @patch("repairs.subprocess.run")
    def test_packet_client_is_read_only_and_explicit(self, run):
        for agent, reader, edit in [
            ("claude", False, False),
            ("claude", True, True),
            ("codex", True, False),
        ]:
            with self.assertRaises(ValueError):
                repairs.invoke(
                    agent,
                    ".",
                    ".",
                    None,
                    "test",
                    False,
                    pipe=True,
                    edit=edit,
                    reader=reader,
                    packet=True,
                )
        run.assert_not_called()
        run.return_value.returncode = 0
        run.return_value.stdout = json.dumps(
            {
                "type": "result",
                "subtype": "success",
                "result": "ok",
                "usage": {"input_tokens": 100, "output_tokens": 10},
            }
        )
        repairs.invoke(
            "claude", ".", ".", None, "test", False, pipe=True, reader=True, packet=True
        )
        args = run.call_args.args[0]
        self.assertEqual(args[args.index("--tools") + 1], "")
        self.assertNotIn("--allowedTools", args)
        self.assertEqual(args[args.index("--system-prompt") + 1], repairs.READER_PROMPT)
        self.assertIn("--strict-mcp-config", args)
