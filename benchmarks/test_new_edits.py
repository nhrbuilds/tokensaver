"""Offline contract checks for the held-out proposals. No model clients."""

import subprocess
import tempfile
import unittest
from pathlib import Path

import edits
from new_edits import CASES


class HeldOutEditTests(unittest.TestCase):
    def test_schedule_and_targets(self):
        self.assertEqual(len(CASES), 3)
        self.assertEqual([c.first for c in CASES], [True, False, True])
        old = {c.name for c in (*edits.CASES, edits.MIGRATION)}
        self.assertEqual(len({c.name for c in CASES} - old), 3)
        self.assertEqual(
            {Path(c.edits[0].filename).suffix for c in CASES}, {".py", ".js", ".php"}
        )
        for case in CASES:
            with self.subTest(case=case.name):
                self.assertIsInstance(case, edits.Case)
                self.assertEqual(case.agent, "claude")
                self.assertIn(len(case.edits), (3, 4))
                self.assertEqual(len({e.filename for e in case.edits}), len(case.edits))
                for edit in case.edits:
                    self.assertIsInstance(edit, edits.Edit)
                    self.assertIn(edit.filename, edits.task_for(case))
                    self.assertEqual(Path(edit.filename).name, edit.filename)
                    self.assertEqual(
                        Path(edit.filename).suffix, Path(case.edits[0].filename).suffix
                    )

    def test_each_edit_replaces_one_unique_whole_block(self):
        for case in CASES:
            for edit in case.edits:
                with self.subTest(case=case.name, file=edit.filename):
                    self.assertTrue(edit.before.strip() and edit.after.strip())
                    self.assertNotEqual(edit.before, edit.after)
                    lines = edit.source.splitlines()
                    old = edit.before.splitlines()
                    self.assertEqual(
                        sum(lines[i : i + len(old)] == old for i in range(len(lines))),
                        1,
                    )

    def test_reference_requires_every_module(self):
        with tempfile.TemporaryDirectory(prefix="held-out-edits-") as tmp:
            root = Path(tmp)
            try:
                probe = subprocess.run(
                    edits._sandbox_command(root, ["true"]),
                    capture_output=True,
                    timeout=5,
                    check=False,
                )
            except (OSError, subprocess.TimeoutExpired):
                self.skipTest("bubblewrap unavailable")
            if probe.returncode:
                self.skipTest("bubblewrap unavailable")

            for case in CASES:
                with self.subTest(case=case.name), tempfile.TemporaryDirectory(
                    dir=root
                ) as project:
                    target = Path(project)
                    for edit in case.edits:
                        (target / edit.filename).write_text(edit.source)
                    self.assertFalse(edits.verify(target, case))
                    for edit in case.edits:
                        (target / edit.filename).write_text(
                            edit.source.replace(edit.before, edit.after, 1)
                        )
                    self.assertTrue(edits.verify(target, case))
                    for edit in case.edits:
                        with self.subTest(missing=edit.filename):
                            path = target / edit.filename
                            corrected = path.read_text()
                            path.write_text(edit.source)
                            self.assertFalse(edits.verify(target, case))
                            path.write_text(corrected)
