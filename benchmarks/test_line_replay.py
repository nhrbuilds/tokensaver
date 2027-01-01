import json
import subprocess
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import line_replay as replay


class LineReplayTests(unittest.TestCase):
    def test_record_charges_fallback_for_every_refusal(self):
        r = json.loads(Path(replay.__file__).with_name("line-replay.json").read_text())
        self.assertEqual(r["cases"], r["eligible"])
        self.assertEqual(r["verified_diffs"] + len(r["misses"]), r["cases"])
        self.assertEqual(r["budget_refused"] + r["diff_refused"], len(r["misses"]))
        self.assertEqual(r["incomplete_evidence"] + r["incorrect_diff"], 0)
        for base, extra, output, pct in (
            (
                "full_tokens",
                "fallback_tokens",
                "tokens_including_fallbacks",
                "saved_percent",
            ),
            (
                "grep_tokens",
                "grep_fallback_tokens",
                "tokens_with_grep_fallback",
                "saved_vs_grep_percent",
            ),
        ):
            self.assertEqual(r[output], r["prompt_tokens"] + r[extra])
            self.assertEqual(r[pct], round(100 * (1 - r[output] / r[base]), 2))

    def test_literal_windows_and_repeated_lines(self):
        files = {
            "a.go": "Value Value\nx\ny\nz\noldValue\n1\n2\n3\n4\n5\nValue\nValue\nend\n",
            "b.go": "value\n1\n2\n3\n// Value\n5\n6\n7\n",
        }
        view, edits = replay.selection("Value", files)
        self.assertEqual(
            view,
            'Target 1 "a.go"\nL1|Value Value\nC2|x\nC3|y\nC4|z\nL5|oldValue\n'
            "C6|1\nC7|2\n...\nC9|4\nC10|5\nL11|Value\nL12|Value\nC13|end\n\n"
            'Target 2 "b.go"\nC1|value\nC2|1\nC3|2\nC4|3\nL5|// Value\nC6|5\nC7|6\nC8|7',
        )
        self.assertEqual(
            edits,
            [
                [1, 1, ["ValueV2 ValueV2"]],
                [1, 5, ["oldValueV2"]],
                [1, 11, ["ValueV2"]],
                [1, 12, ["ValueV2"]],
                [2, 5, ["// ValueV2"]],
            ],
        )

    def test_prompt_needs_exact_original_coordinates(self):
        targets = {"a.go": "A\nB\nneedle\n\nL1|x\n...\n"}
        evidence, _ = replay.selection("needle", targets)
        draft = (
            "instructions\n\n"
            + evidence
            + '\n\nTask\ndo it\n\n["1234567890abcdef1234",'
        )
        self.assertEqual(
            replay.check_prompt(draft, "do it", evidence), "1234567890abcdef1234"
        )
        for old, new in (
            ("C1|A", "C1|a"),
            ("C2|", "C3|"),
            ("C4|\n", ""),
            ("needle", ""),
            ("...", ""),
            ("do it", "other"),
            ("Target 1", "Target 2"),
        ):
            with self.assertRaises(ValueError):
                replay.check_prompt(draft.replace(old, new), "do it", evidence)

    def test_diff_coordinates_across_hunks_and_files(self):
        targets = {"a.go": "hit\nsame\nsame\nhit\n", "b.go": "hit hit"}
        diff = (
            "--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n-hit\n+hitV2\n same\n"
            "@@ -3,2 +3,2 @@\n same\n-hit\n+hitV2\n"
            "--- a/b.go\n+++ b/b.go\n@@ -1,1 +1,1 @@\n-hit hit\n"
            "\\ No newline at end of file\n+hitV2 hitV2\n\\ No newline at end of file\n"
        )
        replay.check_diff(diff, targets, "hit")
        for change in (
            diff.replace("@@ -3,2", "@@ -2,2"),
            diff.replace("+hitV2", "+other", 1),
            diff.replace("+hitV2 hitV2", "+hitV2 hit"),
            diff.partition("--- a/b.go")[0],
            diff.replace(" same", " wrong"),
            diff.replace("+++ b/a.go", "+++ b/x.go"),
            diff.replace("\\ No newline at end of file\n", "", 1),
            diff + "other text\n",
        ):
            with self.assertRaises(ValueError):
                replay.check_diff(change, targets, "hit")

    def test_sample_is_deterministic_and_keeps_all_hits(self):
        files = {"a.go": "Alpha Beta\n", "b.go": "Alpha Beta\n", "c.go": "AlphaExtra\n"}
        choices = replay.candidates(files)
        self.assertEqual(choices, [(3, 3, "Alpha", ["a.go", "b.go", "c.go"])])
        self.assertEqual(
            replay.candidates(dict(reversed(list(files.items())))), choices
        )
        files["b.go"] = "Alpha\n" * 64
        self.assertEqual(replay.candidates(files), [])

    @patch("line_replay.subprocess.run")
    def test_costs_and_generated_reply(self, run):
        files = {"a.go": "Alpha\n", "b.go": "Alpha\n"}
        enc = SimpleNamespace(encode_ordinary=list)

        def invoke(argv, **kwargs):
            self.assertEqual(argv[3:5], ["--match", "Alpha"])
            self.assertEqual(argv[-2:], list(files))
            if argv[2] == "prompt":
                task = argv[6]
                view, _ = replay.selection("Alpha", files)
                draft = f'instructions\n\n{view}\n\nTask\n{task}\n\n["1234567890abcdef1234",'
                return subprocess.CompletedProcess(argv, 0, draft.encode(), b"")
            self.assertEqual(
                json.loads(kwargs["input"]),
                ["1234567890abcdef1234", [1, 1, ["AlphaV2"]], [2, 1, ["AlphaV2"]]],
            )
            diff = "".join(
                f"--- a/{p}\n+++ b/{p}\n@@ -1,1 +1,1 @@\n-Alpha\n+AlphaV2\n"
                for p in files
            )
            return subprocess.CompletedProcess(argv, 0, diff.encode(), b"")

        run.side_effect = invoke
        result = replay.measure("bin", Path("."), files, enc)
        self.assertEqual(result["verified_edits"], 2)
        self.assertEqual(result["tokens_including_fallbacks"], result["prompt_tokens"])
        run.side_effect = None
        run.return_value = subprocess.CompletedProcess([], 1, b"", b"over budget")
        result = replay.measure("bin", Path("."), files, enc)
        self.assertEqual(result["budget_refused"], 1)
        self.assertEqual(result["saved_percent"], 0)
        run.return_value = subprocess.CompletedProcess([], 0, b"incomplete", b"")
        result = replay.measure("bin", Path("."), files, enc)
        self.assertEqual(result["incomplete_evidence"], 1)
        self.assertEqual(
            result["tokens_including_fallbacks"],
            result["full_tokens"] + len("incomplete"),
        )
