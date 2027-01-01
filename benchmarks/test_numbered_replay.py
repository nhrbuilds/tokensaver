"""Offline tests for numbered patch accounting and exact diff replay."""

import json
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import edits
import numbered_replay


class TinyEncoding:
    def encode_ordinary(self, text):
        return text.split()


class NumberedReplayTests(unittest.TestCase):
    def test_historical_cases_and_lazy_optional_import(self):
        self.assertEqual(len(numbered_replay.cases()), len(edits.CASES) + 1)
        self.assertEqual(numbered_replay.cases()[-1], edits.MIGRATION)
        extra = SimpleNamespace(CASES=("extra",))
        with patch.dict(sys.modules, {"new_edits": extra}):
            self.assertEqual(numbered_replay.cases(True)[-1], "extra")

    def test_inclusive_line_ranges_and_reference_shapes(self):
        self.assertEqual(numbered_replay.line_range("a\nb\nc\n", ["b"]), (2, 2))
        self.assertEqual(numbered_replay.line_range("a\nb\nc\n", ["b", "c"]), (2, 3))
        with self.assertRaises(ValueError):
            numbered_replay.line_range("a\nb\na", ["a"])
        case = edits.MIGRATION
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for edit in case.edits:
                (root / edit.filename).write_text(edit.source)
            legacy, numbered = numbered_replay.reference_replies(case, root, "a" * 20)
        legacy_items = json.loads(legacy)
        numbered_items = json.loads(numbered)
        self.assertEqual(legacy_items[1][0], 1)
        self.assertEqual(numbered_items[1][:3], [1, 2, 2])
        self.assertEqual(numbered_items[2][:3], [2, 2, 6])

    def test_prompt_reply_counts_and_exact_diff_equality(self):
        with tempfile.TemporaryDirectory() as temp:
            binary = Path(temp) / "fake-tokensaver"
            binary.write_text(
                "#!/usr/bin/env python3\n"
                "import sys\n"
                "args=sys.argv[1:]\n"
                "if args[0]=='patch' and args[1]=='prompt':\n"
                " print('prompt numbered=' + str('--numbered' in args))\n"
                " print('[\"0123456789abcdef0123\",[1,2,2,[\"new\"]]]')\n"
                "elif args[0]=='patch' and args[1]=='diff':\n"
                " sys.stdin.read()\n"
                " sys.stdout.write('--- a/x.py\\n+++ b/x.py\\n@@ -1 +1 @@\\n-old\\n+new\\n')\n"
                "else: sys.exit(2)\n"
            )
            binary.chmod(0o755)
            row = numbered_replay.run_case(binary, edits.CASES[0], TinyEncoding())
        self.assertTrue(row["diff_equal"])
        self.assertGreater(row["legacy"]["prompt_tokens"], 0)
        self.assertGreater(row["numbered"]["reply_tokens"], 0)
        self.assertEqual(
            row["legacy"]["total_tokens"],
            row["legacy"]["prompt_tokens"] + row["legacy"]["reply_tokens"],
        )


if __name__ == "__main__":
    unittest.main()
