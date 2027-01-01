import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import sessions


def report(*rows):
    return json.dumps({"rows": [dict(label=k, **v) for k, v in rows]})


class UsageTests(unittest.TestCase):
    def test_failures_and_repeats(self):
        out = report(
            ("all", {"calls": 5, "errors": 3, "repeated_calls": 2}),
            ("arguments", {"calls": 2}),
            ("not-found", {"calls": 1}),
            ("ok", {"calls": 2}),
        )
        with patch.object(sessions.subprocess, "check_output", return_value=out):
            usage = sessions.project_usage("ts", "/r", {})
        self.assertEqual({"arguments": 2, "not-found": 1}, usage["failures"])
        self.assertEqual(
            (5, 3, 2), (usage["calls"], usage["errors"], usage["repeated_calls"])
        )

    def test_rejects_inconsistent_categories(self):
        out = report(
            ("all", {"calls": 2, "errors": 2, "repeated_calls": 0}),
            ("tool", {"calls": 1}),
        )
        with (
            patch.object(sessions.subprocess, "check_output", return_value=out),
            self.assertRaises(ValueError),
        ):
            sessions.project_usage("ts", "/r", {})

    @unittest.skipUnless(os.environ.get("TOKENSAVER_BINARY"), "set TOKENSAVER_BINARY")
    def test_real_binary_without_records(self):
        with tempfile.TemporaryDirectory() as tmp:
            home, root = Path(tmp) / "home", Path(tmp) / "root"
            home.mkdir()
            root.mkdir()
            usage = sessions.project_usage(
                os.environ["TOKENSAVER_BINARY"], root, sessions.isolated_env(home)
            )
        self.assertEqual(
            (0, 0, 0, {}),
            (
                usage["calls"],
                usage["errors"],
                usage["repeated_calls"],
                usage["failures"],
            ),
        )


if __name__ == "__main__":
    unittest.main()
