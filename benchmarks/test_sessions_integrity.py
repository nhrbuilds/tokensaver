import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import compare
import provenance
import sessions


def usage():
    return {"calls": 0, "errors": 0, "failures": {}, "repeated_calls": 0}


def ok_result(answer):
    return {
        "answer": answer,
        "calls": [],
        "first_input": 1,
        "input_including_cache": 1,
        "input_uncached": 1,
        "output": 1,
        "reasoning": 1,
        "steps": 1,
        "reported_cost": 0,
    }


class ProjectStateTests(unittest.TestCase):
    def snapshot(self, root):
        return sessions.project_state(Path(root))

    def test_detects_content_change_deletion_addition_and_type_change(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "theme.ini").write_text("mode=dark\nsize=9\n")
            (root / "keep.txt").write_text("keep\n")
            before = self.snapshot(root)
            (root / "keep.txt").write_text("changed\n")
            self.assertNotEqual(before, self.snapshot(root))
            (root / "keep.txt").write_text("keep\n")
            (root / "added.txt").write_text("new\n")
            self.assertNotEqual(before, self.snapshot(root))
            (root / "added.txt").unlink()
            (root / "keep.txt").unlink()
            self.assertNotEqual(before, self.snapshot(root))
            (root / "keep.txt").write_text("keep\n")
            (root / "theme.ini").unlink()
            (root / "theme.ini").mkdir()
            self.assertNotEqual(before, self.snapshot(root))

    def test_symlinks_are_not_followed(self):
        with tempfile.TemporaryDirectory() as tmp, tempfile.TemporaryDirectory() as out:
            root = Path(tmp)
            outside = Path(out)
            (outside / "secret.txt").write_text("one\n")
            os.symlink(outside / "secret.txt", root / "link")
            before = self.snapshot(root)
            (outside / "secret.txt").write_text("two\n")
            self.assertEqual(before, self.snapshot(root))
            (root / "link").unlink()
            os.symlink(outside, root / "link")
            self.assertNotEqual(before, self.snapshot(root))


class TrialIntegrityTests(unittest.TestCase):
    def test_task_22_mutation_is_disqualified_for_both_arms(self):
        def mutating(root, model, prompt, env=None):
            (root / "theme.ini").write_text("mode=light\nsize=6\n")
            return ok_result("dark 9")

        for enabled in (False, True):
            with (
                self.subTest(enabled=enabled),
                patch.object(sessions, "run", side_effect=mutating),
                patch.object(sessions, "project_usage", return_value=usage()),
            ):
                row = sessions.trial(
                    (sessions.MODELS[0], 22, 0, enabled), Path("x"), {}
                )
            self.assertFalse(row["passed"])
            self.assertFalse(row["fixture_verified"])
            self.assertTrue(row.get("fixture_changes"))
            self.assertEqual("fixture_modified", row.get("failure"))
            # Usage and observed answer details survive disqualification.
            self.assertEqual("dark 9", row["answer"])
            self.assertEqual(0, row["mcp_calls"])
            self.assertIn("steps", row)

    def test_legitimate_edit_grading_still_passes(self):
        def answering(root, model, prompt, env=None):
            return ok_result("return count * price + fee")

        with (
            patch.object(sessions, "run", side_effect=answering),
            patch.object(sessions, "project_usage", return_value=usage()),
        ):
            row = sessions.trial((sessions.MODELS[0], 0, 0, False), Path("x"), {})
        self.assertTrue(row["passed"])
        self.assertTrue(row["fixture_verified"])
        self.assertEqual([], row.get("fixture_changes", []))

    def test_run_failure_preserves_usage_and_integrity(self):
        def failing(root, model, prompt, env=None):
            (root / "theme.ini").write_text("mode=light\nsize=6\n")
            raise RuntimeError("provider.free-limit")

        with patch.object(sessions, "run", side_effect=failing):
            row = sessions.trial((sessions.MODELS[0], 22, 0, True), Path("x"), {})
        self.assertFalse(row["passed"])
        self.assertFalse(row["fixture_verified"])
        self.assertEqual("provider.free-limit", row["failure"])


class UsageTelemetryTests(unittest.TestCase):
    def test_project_usage_reads_failure_specific_repeats(self):
        payload = {
            "rows": [
                {
                    "label": "all",
                    "calls": 4,
                    "errors": 1,
                    "repeated_calls": 3,
                    "repeated_successful_calls": 2,
                    "repeated_failed_calls": 1,
                },
                {"label": "not-found", "calls": 1},
            ]
        }
        with patch.object(
            sessions.subprocess, "check_output", return_value=json.dumps(payload)
        ):
            usage = sessions.project_usage(Path("tokensaver"), Path("."), {})
        self.assertEqual(1, usage["repeated_failed_calls"])
        self.assertEqual(2, usage["repeated_successful_calls"])
        self.assertEqual(3, usage["repeated_calls"])

    def test_trial_records_all_repeats_and_failures_apart(self):
        telemetry = {
            "calls": 2,
            "errors": 1,
            "failures": {"not-found": 1},
            "repeated_calls": 3,
            "repeated_successful_calls": 2,
            "repeated_failed_calls": 1,
            "telemetry_calls": 2,
        }
        with (
            patch.object(sessions, "run", return_value=ok_result("dark 9")),
            patch.object(sessions, "project_usage", return_value=telemetry),
        ):
            row = sessions.trial((sessions.MODELS[0], 22, 0, False), Path("x"), {})
        self.assertEqual(3, row["mcp_repeats"])
        self.assertEqual(1, row["mcp_repeat_failures"])
        self.assertEqual(2, row["mcp_repeated_successes"])


class MeteringProvenanceTests(unittest.TestCase):
    def test_opencode_is_a_measured_dependency(self):
        self.assertIn("opencode.py", sessions.BENCHMARK_FILES)

    def test_local_imports_of_measured_files_are_all_digested(self):
        import ast

        base = Path(__file__).resolve().parent
        digested = set(sessions.BENCHMARK_FILES)
        for name in sessions.BENCHMARK_FILES:
            if not name.endswith(".py"):
                continue
            tree = ast.parse((base / name).read_text())
            for node in ast.walk(tree):
                if isinstance(node, ast.Import):
                    mods = [alias.name.split(".")[0] for alias in node.names]
                elif isinstance(node, ast.ImportFrom) and node.module:
                    mods = [node.module.split(".")[0]]
                else:
                    continue
                for mod in mods:
                    if (base / (mod + ".py")).exists():
                        self.assertIn(
                            mod + ".py", digested, f"{name} imports {mod}.py"
                        )

    def test_requirements_pin_the_tokenizer_dependency(self):
        base = Path(__file__).resolve().parent
        self.assertIn("requirements.txt", sessions.BENCHMARK_FILES)
        requirements = (base / "requirements.txt").read_text()
        self.assertIn("tiktoken==0.14.0", requirements)
        self.assertIn('tiktoken.__version__ != "0.14.0"', (base / "measure.py").read_text())

    def test_changing_metering_code_invalidates_a_modern_recording(self):
        import test_provenance

        real = provenance.sha256_file

        def altered(path):
            if Path(path).name == "opencode.py":
                return "0" * 64
            return real(path)

        rows = test_provenance.modern_rows()
        self.assertTrue(compare.compare(rows)["provenance_pass"])
        with patch.object(provenance, "sha256_file", side_effect=altered):
            self.assertNotEqual(rows[0]["benchmark_sha256"], sessions.benchmark_sha256())
            report = compare.compare(rows)
        self.assertFalse(report["provenance_pass"])
        self.assertTrue(
            any("benchmark_sha256" in error for error in report["provenance"]["errors"])
        )


if __name__ == "__main__":
    unittest.main()
