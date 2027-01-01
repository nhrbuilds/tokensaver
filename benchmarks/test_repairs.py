import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import repairs


class RepairTests(unittest.TestCase):
    @patch("repairs.project_usage")
    @patch("repairs.invoke")
    @patch("repairs.make_brief")
    def test_first_prompt_keeps_native_tools_without_registering_mcp(self, make, invoke, usage):
        make.return_value = "selected evidence"
        with tempfile.TemporaryDirectory() as tmp:
            fixture = Path(tmp) / "project"
            prompt, expected = repairs.prepare(fixture, "settings")
            for enabled in (False, True):
                usage.return_value = {
                    "calls": int(enabled),
                    "errors": 0,
                    "original_bytes": 0,
                    "returned_bytes": 0,
                }
                invoke.return_value = {"answer": expected}
                row = repairs.trial(
                    "codex",
                    Path("tokensaver"),
                    fixture,
                    "settings",
                    enabled,
                    prompt,
                    expected,
                    guided=False,
                    diagnose=False,
                    brief=True,
                )
                self.assertTrue(row["passed"])
                self.assertEqual(row["mcp_calls"], 0)
                self.assertEqual(row["brief_calls"], int(enabled))
                self.assertIsNone(invoke.call_args.args[3])
                self.assertTrue(invoke.call_args.kwargs["pipe"])
                self.assertEqual(invoke.call_args.args[4] == make.return_value, enabled)
            make.assert_called_once()

    def test_codex_inclusive_counts(self):
        tool = {
            "type": "item.completed",
            "item": {"type": "command_execution", "command": "cat run.log", "exit_code": 0},
        }
        result = repairs.parse_events(
            "codex",
            [
                tool,
                tool,
                {"type": "item.completed", "item": {"type": "agent_message", "text": "ok"}},
                {
                    "type": "turn.completed",
                    "usage": {
                        "input_tokens": 100,
                        "cached_input_tokens": 75,
                        "output_tokens": 15,
                        "reasoning_output_tokens": 9,
                    },
                },
            ],
        )
        self.assertEqual(result["total"], 115)
        self.assertEqual(result["cache_read"], 75)
        self.assertEqual(result["repeats"], 1)
        self.assertNotIn("cat run.log", str(result))

    def test_claude_cache_and_error(self):
        result = repairs.parse_events(
            "claude",
            [
                {
                    "type": "assistant",
                    "message": {
                        "content": [{"type": "tool_use", "name": "Read", "input": {"path": "source"}}]
                    },
                },
                {"type": "user", "message": {"content": [{"type": "tool_result", "is_error": True}]}},
                {
                    "type": "result",
                    "subtype": "success",
                    "result": "ok",
                    "usage": {
                        "input_tokens": 4,
                        "cache_creation_input_tokens": 6,
                        "cache_read_input_tokens": 90,
                        "output_tokens": 5,
                    },
                },
            ],
        )
        self.assertEqual(result["input"], 100)
        self.assertEqual(result["total"], 105)
        self.assertEqual(result["failed_tools"], 1)
        self.assertIsNone(result["reasoning"])

    def test_no_partial_responses(self):
        for agent in ("codex", "claude"):
            with self.assertRaises(RuntimeError):
                repairs.parse_events(agent, [{"type": "error"}])

    @patch("repairs.test_go")
    def test_grade_only_runs_known_code(self, test):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            source = root / "utf16.go"
            source.write_text("return x\n")
            expected = "return x\nreturn y"
            for answer in ("return z", "return x\nreturn y\nextra", "other\nreturn y"):
                self.assertFalse(repairs.grade(root, "utf16", answer, expected))
                self.assertEqual(source.read_text(), "return x\n")
            test.assert_not_called()
            for answer in ("return y", expected, "`return x`\n`return y`"):
                source.write_text("return x\n")
                self.assertTrue(repairs.grade(root, "utf16", answer, expected))
                self.assertEqual(source.read_text(), "return y\n")
            self.assertEqual(test.call_count, 3)

    def test_settings(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "project"
            _, answer = repairs.prepare(root, "settings")
            self.assertTrue(repairs.grade(root, "settings", answer, answer))
            self.assertFalse(repairs.grade(root, "settings", answer + " extra", answer))
