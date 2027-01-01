"""Check paired edit accounting and model isolation without client calls."""

import json
import unittest
from unittest.mock import patch

import patch_sessions as study
import repairs


class PatchSessionsTests(unittest.TestCase):
    def test_controls_and_fallback(self):
        data = study.recorded()
        combined = study.report(data)["combined"]
        exact = combined["native_to_exact"]
        self.assertEqual(exact["tokens"], [139272, 14138])
        self.assertEqual(exact["passed"], [8, 8])
        self.assertEqual(exact["both_passed_at_least_90"], 6)
        numbered = combined["native_to_numbered"]
        self.assertEqual(numbered["failed_proposals"], ["retry", "reservation"])
        self.assertEqual(numbered["both_passed_at_least_90"], 3)
        self.assertEqual(numbered["with_native_fallback_tokens"], 49982)
        group = study.mixed_sample(data)
        self.assertEqual(group["sessions_per_side"], 15)
        self.assertEqual(group["tokens"], [388079, 27724])
        self.assertEqual(group["excluding_cache_reads"], [207735, 27724])
        self.assertEqual(group["both_passed_at_least_90"], 12)
        self.assertEqual(study.free_pair()["tokens"], [23381, 9403])

    def test_invalid_records(self):
        for key, value in [
            ("model", "other"),
            ("fixture", "wrong"),
            ("tools", ["Read"]),
            ("applied", False),
            ("cache_read", -1),
            ("total", 0),
            ("enabled", False),
        ]:
            data = study.recorded()
            data["original"][1][key] = value
            with self.assertRaises(ValueError):
                study.report(data)
        data = study.recorded()
        data["fresh"].pop()
        with self.assertRaises(ValueError):
            study.report(data)

    def test_failed_attempt_is_never_a_cheap_win(self):
        data = study.recorded()
        r = data["original"][1]
        r.update(failure="behavior", passed=False)
        result = study.report(data)["original"]["native_to_exact"]
        self.assertEqual(result["both_passed_at_least_90"], 2)
        self.assertEqual(result["behavior_failures"], ["shipping"])
        self.assertEqual(result["with_native_fallback_tokens"], 9123 + 13529)

    @patch("repairs.subprocess.run")
    def test_command_settings(self, run):
        for agent, kwargs in [
            ("codex", {}),
            ("claude", {"reader": True}),
            ("claude", {"packet": True}),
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
                    patch_session=True,
                    **kwargs,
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
        for edit in (True, False):
            repairs.invoke(
                "claude",
                ".",
                ".",
                None,
                "test",
                False,
                pipe=True,
                patch_session=True,
                edit=edit,
            )
            cmd = run.call_args.args[0]
            self.assertEqual(
                cmd[cmd.index("--system-prompt") + 1], repairs.PATCH_PROMPT
            )
            self.assertEqual(
                cmd[cmd.index("--tools") + 1], "Read,Grep,Glob,Edit" if edit else ""
            )
            self.assertEqual("--allowedTools" in cmd, edit)
            self.assertEqual(
                json.loads(cmd[cmd.index("--mcp-config") + 1]), {"mcpServers": {}}
            )
            self.assertEqual(run.call_args.kwargs["input"], "test")
