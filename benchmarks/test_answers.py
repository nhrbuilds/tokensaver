import json
import unittest
from pathlib import Path
from unittest.mock import patch

import sessions


class AnswerTests(unittest.TestCase):
    def test_caps_and_keeps_ordinary_answers(self):
        for text in (
            "store.go:27:3 undefined: invalid reference",
            "return price * count - fee",
            "strings.Reader.Seek: negative position|1|io.EOF|2|-1",
        ):
            self.assertEqual(text, sessions.keep_answer(text))
        self.assertEqual(2000, len(sessions.keep_answer("ok " * 1000)))

    def test_withholds_credential_shapes(self):
        for text in (
            "password = hunter2",
            "Authorization: Bearer abcdefgh1234",
            "-----BEGIN PRIVATE KEY-----",
            "redis://:pw@host",
            '{"password": "hunter2"}',
            "'api_key': 'x1'",
            "AKIA" + "0" * 16,
            "A" * 40,
            "x " * 3000 + "api_key=1",
        ):
            self.assertNotIn(text[:20], sessions.keep_answer(text))

    def test_trial_records_answer(self):
        data = {"answer": "nope", "calls": [], "reported_cost": 0}
        with (
            patch.object(sessions, "run", return_value=dict(data)),
            patch.object(
                sessions,
                "project_usage",
                return_value={
                    "calls": 0,
                    "errors": 0,
                    "failures": {},
                    "repeated_calls": 0,
                },
            ),
        ):
            row = sessions.trial((sessions.MODELS[0], 6, 0, False), Path("x"), {})
        self.assertEqual(("nope", False), (row["answer"], row["passed"]))

    def test_older_recordings_still_score(self):
        rows = json.loads(
            Path(__file__).with_name("opencode-subq-pilot-3.json").read_text()
        )["rows"]
        self.assertFalse(any("answer" in r for r in rows))
        import opencode_focus_pilot as pilot

        self.assertEqual(6, pilot.summarize(rows)["focus"]["passed"])


if __name__ == "__main__":
    unittest.main()
