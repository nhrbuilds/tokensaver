"""Offline checks for the file-creation study."""

import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import create_sessions as c
import test_standalone


class CreationTests(unittest.TestCase):
    def test_helper(self):
        for name in c.CLIENTS:
            result = test_standalone.StandaloneTest().run_script(
                [name, "create"], "reviewed prompt\n"
            )
            self.assertEqual(result.returncode, 0)
            details = json.loads(result.stdout)
            self.assertEqual(details["stdin"], "reviewed prompt\n")
            args = details["args"]
            if name == "codex":
                self.assertEqual(args[args.index("--sandbox") + 1], "read-only")
                self.assertFalse(Path(details["file"]).exists())
                rules = details["rules"]
            else:
                self.assertEqual(args[args.index("--tools") + 1], "")
                rules = args[args.index("--system-prompt") + 1]
            self.assertIn("new files", rules)

    def test_commands(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for client in c.CLIENTS:
                read = c.standalone.native_command(client, root, "read")
                edit = c.standalone.native_command(
                    client, root, "edit", edit=True, effort="medium"
                )
                if client == "codex":
                    self.assertIn("read-only", read)
                    self.assertIn("workspace-write", edit)
                    self.assertIn('model_reasoning_effort="medium"', edit)
                else:
                    self.assertIn("Read,Grep,Glob", read)
                    self.assertIn("Read,Grep,Glob,Edit,Write", edit)
                    self.assertIn("medium", edit)

    def test_context_and_unexpected_files(self):
        case = c.CASES[0]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for name, body in (case.sources | case.create).items():
                (root / name).write_text(body)
            self.assertTrue(c.check_files(root, case))
            extra = root / "extra"
            extra.write_text("data")
            with patch("subprocess.run") as run:
                self.assertFalse(c.verify(root, case))
                extra.unlink()
                (root / "rates.py").write_text("changed")
                self.assertFalse(c.verify(root, case))
                run.assert_not_called()

    def test_mutations_must_fail(self):
        case = c.CASES[0]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for name, body in (case.sources | case.create).items():
                (root / name).write_text(body)
            with patch("subprocess.run") as run:
                run.return_value.returncode = 0
                run.return_value.stdout = b"passed"
                self.assertFalse(c.verify(root, case))
                self.assertEqual(run.call_count, 2)

    def test_results(self):
        report = c.report(c.recorded())
        self.assertEqual(report["low"]["initial"]["all"]["passed"], [6, 2])
        self.assertEqual(report["low"]["revised"]["claude"]["passed"], [3, 3])
        self.assertEqual(report["codex_medium"]["regressions"], 1)

    def test_report_validates_pairs(self):
        for field, value in [
            ("agent", "x"),
            ("fixture", "x"),
            ("total", 0),
            ("cache_read", -1),
            ("passed", False),
            ("effort", "high"),
            ("prompt_bytes", 1),
            ("tools", ["Write"]),
        ]:
            data = c.recorded()
            row = next(r for r in data["low"]["revised"] if r["passed"])
            row[field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                c.report(data)
        for extra in (False, True):
            data = c.recorded()
            rows = data["medium"]["native"]
            if extra:
                rows.append(rows[0])
            else:
                rows.pop()
            with self.assertRaises(ValueError):
                c.report(data)
