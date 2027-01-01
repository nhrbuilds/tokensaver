"""Offline fixture and proposal tests; no binary or model client required."""

import json
import subprocess
import tempfile
import unittest
from pathlib import Path

import line_behavior
import line_edits


def sandbox_ready():
    with tempfile.TemporaryDirectory() as temp:
        try:
            result = subprocess.run(
                line_behavior.edits._sandbox_command(
                    Path(temp), ["python3", "-B", "-c", "pass"]
                ),
                check=False,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=5,
            )
            return result.returncode == 0
        except (OSError, subprocess.TimeoutExpired):
            return False


SANDBOX_READY = sandbox_ready()


class LineEditTests(unittest.TestCase):
    def test_cases_have_natural_multifile_match_targets(self):
        for case in line_edits.CASES:
            with self.subTest(case=case.name):
                self.assertGreaterEqual(len(case.sources), 4)
                self.assertLessEqual(len(case.sources), 7)
                for filename, source in case.sources.items():
                    self.assertTrue(
                        any(
                            match in line
                            for match in case.matches
                            for line in source.splitlines()
                        ),
                        filename,
                    )
                for change in case.changes:
                    self.assertIn(change.filename, case.sources)
                    self.assertEqual(
                        sum(
                            line == change.before
                            for line in case.sources[change.filename].splitlines()
                        ),
                        1,
                    )

    def test_expected_contents_preserve_untargeted_matching_lines(self):
        case = line_edits.CASES[0]
        expected = line_edits.expected_contents(case)
        self.assertIn('"delay_s": job["delay_ms"] // 1000', expected["wire.py"])
        self.assertIn('"delay_ms": _wire_ms(row["delay_s"])', expected["wire.py"])
        self.assertNotIn('"delay_s": value}', expected["settings.py"])
        self.assertEqual(set(expected), set(case.sources))

    def test_proposals_are_ordered_and_one_based(self):
        case = line_edits.CASES[2]
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            line_edits.write_project(root, case)
            reply = json.loads(line_edits.proposal(case, root, "a" * 20))
            self.assertEqual(reply[0], "a" * 20)
            for row, change in zip(reply[1:], case.changes, strict=True):
                target, line_number, replacement = row
                self.assertEqual(
                    target, line_edits.targets(case).index(change.filename) + 1
                )
                self.assertEqual(
                    line_edits.sources_line_number(
                        case.sources[change.filename], change.before
                    ),
                    line_number,
                )
                self.assertEqual(replacement, list(change.after))

    def test_prompt_and_diff_use_same_matches_and_file_order(self):
        case = line_edits.CASES[1]
        expected = [
            "patch",
            "prompt",
            "--task",
            line_edits.task_for(case),
            *line_edits.match_flags(case),
            *line_edits.targets(case),
        ]
        self.assertEqual(line_edits.command_args("prompt", case), expected)
        self.assertEqual(
            line_edits.command_args("diff", case),
            ["patch", "diff", *line_edits.match_flags(case), *line_edits.targets(case)],
        )

    def test_recordings_include_failures_and_free_model(self):
        def recorded(name):
            return json.loads(
                Path(line_edits.__file__).with_name(name + ".json").read_text()
            )

        initial = recorded("line-pilot")
        repeated = recorded("line-repeat")
        final = recorded("line-tiny")
        self.assertEqual([len(initial), len(repeated), len(final)], [6, 3, 2])
        for case in line_edits.CASES:
            runs = [r for r in initial + repeated + final if r["agent"] == case.client]
            self.assertEqual(len({r["fixture"] for r in runs}), 1)
            self.assertEqual(sum(not r["enabled"] for r in runs), 1)
            for row in runs:
                self.assertEqual(row["case"], case.name)
                self.assertEqual(row["matches"], list(case.matches))
                self.assertEqual(row["files"], len(case.sources))
                self.assertNotIn("answer", row)
                total = row["input"] + row["output"]
                if case.client == "opencode":
                    self.assertTrue(row["model"].endswith("-free"))
                    self.assertEqual(row["usd"], 0)
                    total += row["reasoning"]
                self.assertEqual(row["total"], total)
        self.assertEqual(
            [r["passed"] for r in initial if r["enabled"]], [False, True, False]
        )
        self.assertEqual([r["passed"] for r in repeated], [False, True, True])
        self.assertEqual([r["passed"] for r in final], [False, True])

    def test_delay_repeat_has_a_matched_control(self):
        rows = json.loads(Path(__file__).with_name("line-diagnostic.json").read_text())
        self.assertEqual(len(rows), 2)
        self.assertEqual({r["enabled"] for r in rows}, {True, False})
        for field in ("fixture", "model", "effort", "case"):
            self.assertEqual(rows[0][field], rows[1][field])
        for row in rows:
            self.assertEqual(row["case"], "delay-units")
            self.assertTrue(row["passed"] and row["applied"])
            self.assertIsNone(row["failure"])
            self.assertEqual(row["total"], row["input"] + row["output"])

    def _expected_root(self, case, temp):
        root = Path(temp) / "project"
        root.mkdir()
        for name, text in line_edits.expected_contents(case).items():
            (root / name).write_text(text)
        return root

    @unittest.skipUnless(SANDBOX_READY, "Bubblewrap runtime unavailable")
    def test_behavior_labels_for_delay_options_wire_and_syntax(self):
        case = line_edits.CASES[0]
        with tempfile.TemporaryDirectory() as temp:
            root = self._expected_root(case, temp)
            self.assertIsNone(line_behavior.diagnose(root, case))

            path = root / "settings.py"
            source = path.read_text()
            correct = '    value = DEFAULT_DELAY_S if options.get("delay_s") is None else options["delay_s"]'
            path.write_text(
                source.replace(
                    correct, '    value = options.get("delay_s") or DEFAULT_DELAY_S'
                )
            )
            self.assertEqual(line_behavior.diagnose(root, case), "DELAY_OPTIONS_ZERO")

            path.write_text(source)
            wire = root / "wire.py"
            original = wire.read_text()
            wire.write_text(
                original.replace(
                    "if type(value) is not int or value < 0:",
                    "if not isinstance(value, int) or value < 0:",
                )
            )
            self.assertEqual(line_behavior.diagnose(root, case), "DELAY_WIRE_TYPE")

            wire.write_text(original.replace("return value * 1000", "return value"))
            self.assertEqual(
                line_behavior.diagnose(root, case), "DELAY_WIRE_CONVERSION"
            )

            wire.write_text(original)
            path.write_text("def invalid syntax(:\n" + source)
            self.assertEqual(
                line_behavior.diagnose(root, case), "TEST_IMPORT_OR_SYNTAX"
            )

    @unittest.skipUnless(SANDBOX_READY, "Bubblewrap runtime unavailable")
    def test_behavior_labels_for_label_and_pagination(self):
        label_case = line_edits.CASES[1]
        with tempfile.TemporaryDirectory() as temp:
            root = self._expected_root(label_case, temp)
            self.assertIsNone(line_behavior.diagnose(root, label_case))
            path = root / "cache.py"
            source = path.read_text().replace(
                "result.setdefault(normalized, label)", "result[normalized] = label"
            )
            path.write_text(source)
            self.assertEqual(
                line_behavior.diagnose(root, label_case), "LABEL_CACHE_FIRST_SPELLING"
            )

        page_case = line_edits.CASES[2]
        with tempfile.TemporaryDirectory() as temp:
            root = self._expected_root(page_case, temp)
            self.assertIsNone(line_behavior.diagnose(root, page_case))
            path = root / "query.py"
            source = path.read_text().replace(
                "return (page - 1) * size", "return page * size"
            )
            path.write_text(source)
            self.assertEqual(line_behavior.diagnose(root, page_case), "PAGE_OFFSET")

    def test_client_assignments(self):
        self.assertEqual(
            [case.client for case in line_edits.CASES], ["codex", "claude", "opencode"]
        )


if __name__ == "__main__":
    unittest.main()
