import json
import unittest
from pathlib import Path

import opencode_reader_trials as trials
import opencode_requests as requests
import sessions


class OpenCodeRequestsTests(unittest.TestCase):
    def test_recording(self):
        recorded = json.loads(
            Path(__file__).with_name("opencode-requests.json").read_text()
        )
        rows = recorded["rows"]
        self.assertEqual(requests.summary(rows), recorded["totals"])
        self.assertEqual(len(trials.prompts()), len(sessions.TASKS))
        for invalid in [
            rows[:-1],
            rows + rows[:1],
            [dict(rows[0], reader={"tools": 1, "request_tokens": 12}), *rows[1:]],
        ]:
            with self.assertRaises(ValueError):
                requests.summary(invalid)

    def test_request_integrity(self):
        data = {
            "model": "sample",
            "messages": [
                {"role": "system", "content": "review"},
                {"role": "user", "content": "question"},
            ],
        }
        self.assertEqual(0, requests.validate_request(data, "question", "reader"))
        for invalid in [
            dict(data, model="other"),
            dict(data, tools=[{}]),
            dict(data, messages=data["messages"] * 2),
        ]:
            with self.assertRaises(ValueError):
                requests.validate_request(invalid, "question", "reader")
        with self.assertRaises(ValueError):
            requests.validate_request(data, "other", "reader")

    def test_usage(self):
        usage = "opencode reported 115 tokens (90 input including 53 cache reads, 20 output, 5 reasoning)"
        counts = trials.reader_usage(usage)
        self.assertEqual([counts[k] for k in trials.COUNTS], [90, 20, 5])
        for bad in [
            "",
            usage * 2,
            usage.replace("115", "114"),
            usage.replace("53", "91"),
        ]:
            with self.assertRaises(ValueError):
                trials.reader_usage(bad)

    def test_live_report_requires_complete_matched_trials(self):
        prompts = trials.prompts()
        rows = []
        for job in trials.schedule():
            _, i, _, reader = job
            rows.append(
                {
                    **dict(zip(trials.KEYS, job, strict=True)),
                    "family": sessions.FAMILIES[i],
                    "fixture": "sample",
                    "input_including_cache": 8 if reader else 98,
                    "output": 1,
                    "reasoning": 1,
                    "reported_cost": 0,
                    "tool_calls": 0 if reader else 2,
                    "passed": True,
                    "format_ok": True,
                    "prompt_digest": prompts[i],
                }
            )
        score = trials.report(rows, prompts)
        self.assertEqual(1, score["workflow_coverage"])
        self.assertEqual(144, score["both_passed_saved_90"])
        self.assertAlmostEqual(0.9, score["reduction"])
        for broken in [rows[:-1], rows + rows[:1]]:
            with self.assertRaises(ValueError):
                trials.report(broken, prompts)
        case = next(row for row in rows if row["reader"])
        for key, value in [
            ("fixture", "bad"),
            ("reported_cost", 1),
            ("tool_calls", 1),
            ("prompt_digest", "wrong"),
            ("output", -1),
            ("failure", "error"),
        ]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                trials.report(
                    [dict(r, **{key: value}) if r is case else r for r in rows], prompts
                )
        for row in rows:
            if row["reader"] and row["family"] == "docs":
                row.update(passed=False, format_ok=False)
        failed = trials.report(rows, prompts)
        self.assertEqual(12, failed["regressions"])
        self.assertEqual(12, failed["format_regressions"])
        self.assertEqual(0.9, failed["workflow_coverage"])
        self.assertEqual(132, failed["both_passed_saved_90"])
