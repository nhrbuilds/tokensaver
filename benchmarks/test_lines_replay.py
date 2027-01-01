import json
import unittest
from pathlib import Path

from lines_replay import decode, lines, positions, report, revision, unpack


class LineReplayTests(unittest.TestCase):
    def test_changes_to_unindexed_rows(self):
        text = "public\npassword=synthetic-one\n"
        tag = revision(lines(text), {2})
        prior = decode(tag + " full 2\n" + text)
        patch = json.dumps([[2, 1, "password=synthetic-two"]])
        current = decode(tag + " edits 2\n" + patch, prior)
        self.assertEqual(current, (tag, "public\npassword=synthetic-two", {2}))
        for bad in (
            "lines unchanged\n",
            tag + ' edits 2\n[[1,1,"public\\n"]]',
            tag + " edits 3\n" + patch,
            tag + " full 2\ndamaged\npassword=synthetic-one\n",
            tag + ' edits 2\n[[0,0,""]]',
            tag + ' edits 2\n[[1,-1,""]]',
            tag + ' edits 2\n[[3,1,""]]',
        ):
            with self.subTest(response=bad), self.assertRaises(ValueError):
                decode(bad, prior)

    def test_blocks_and_retained_base(self):
        raw = "dir/一\r\ndir/@two\ndir/three"
        tag = revision(lines(raw), set())
        block = "@3 dir/\n一\r\n@two\nthree"
        prior = decode(tag + " blocks\n" + block)
        self.assertEqual(prior, (tag, raw, set()))
        self.assertEqual(decode("lines unchanged\n", prior), prior)
        with self.assertRaises(ValueError):
            decode("lines unchanged\n", (tag, raw + "\n", set()))
        change = json.dumps([[1, 3, block]])
        self.assertEqual(decode(tag + " grouped\n" + change, prior), prior)
        for malformed in ("@3 x\none\n", "@2 x\ny\nz", "@3 \nx\ny\nz", "@bad"):
            with self.assertRaises(ValueError):
                unpack(malformed)
        for spec in ("0", "-1", "1,1", "2-1", "1-5,4", "10001"):
            with self.assertRaises(ValueError):
                positions(spec)

    def test_recording(self):
        saved = json.loads(Path(__file__).with_name("lines-replay.json").read_text())
        self.assertEqual(report(saved["rows"]), saved)
        self.assertEqual(saved["repeats"]["calls"], 132)
        with self.assertRaises(ValueError):
            report(saved["rows"][:-1])
        with self.assertRaises(ValueError):
            report(saved["rows"][::-1])
