import tempfile
import unittest
from pathlib import Path

import locate_replay as replay
import locate_sessions


class LocateReplayTests(unittest.TestCase):
    def test_matching_lines(self):
        raw = "src/orders/main.ts:1:a:a\nsrc/orders/main.ts:2:a\nsrc/orders/other.ts:5:a\n"
        expected = [replay.lines(raw)]
        header = "Indexed source · matching lines (1-based): files=2 lines=3\n"
        row = 'in "src/orders/" "main.ts":1-2 "other.ts":5'
        replay.verify(header + row, ["a"], expected, "", False)
        for broken in (
            row.replace("1-2", "1,3"),
            row.replace("other", "main"),
            row.replace("src/", ""),
            row.replace(":5", ":5,5"),
        ):
            with self.assertRaises(ValueError):
                replay.verify(header + broken, ["a"], expected, "", False)

    def test_counts_and_shared(self):
        expected = [{"one.py": [1, 2], "two.py": [4]}, {"two.py": [3, 4]}]
        terms = ["p", "q"]
        header = 'Indexed source · matching line {}\n1 "p": files=2 lines=3\n2 "q": files=1 lines=2\n'
        for mode, body in [
            ("counts", header.format("counts") + '"one.py" 1:2\n"two.py" 1:1 2:2'),
            (
                "summary",
                header.format("totals") + 'Files containing all terms (1)\n"two.py"',
            ),
        ]:
            replay.verify(body, terms, expected, mode, False)
            for damaged in [
                body.replace("two", "three"),
                body.replace("lines=3", "lines=2"),
            ]:
                with self.assertRaises(ValueError):
                    replay.verify(damaged, terms, expected, mode, False)

    def test_windows(self):
        self.assertEqual(
            ['"one.ts"', "1 B3-10/12:界aaaé", "2:aa"],
            replay.windows("one.ts:1:..界aaaé..\r\none.ts:2:aa\n", "aa", radius=1),
        )

    def test_migration(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            answer = locate_sessions.fixture(root)
            self.assertEqual(42, len(list((root / "src").iterdir())))
            self.assertIn("src/worker05.ts", answer)
            self.assertEqual(5, len(answer.split("|")))
