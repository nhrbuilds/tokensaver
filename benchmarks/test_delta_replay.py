"""Verify the independent decoder used to score MCP rechecks."""

import json
import unittest

from delta_replay import reconstruct, revision


class DeltaTests(unittest.TestCase):
    def test_wire_reconstruction(self):
        old = "a\r\nb\nc\nlast"
        base = (revision(old), old)
        new = "added\na\r\nc\n新"
        tag = revision(new)
        edits = [[1, 0, "added\n"], [2, 1, ""], [4, 1, "新"]]
        self.assertEqual(reconstruct(base[0] + " full\n" + old, None), base)
        self.assertEqual(reconstruct("delta unchanged\n", base), base)
        self.assertEqual(
            reconstruct(tag + " edits\n" + json.dumps(edits), base), (tag, new)
        )
        self.assertEqual(
            reconstruct(revision("") + " full\n", base), (revision(""), "")
        )

    def test_rejects_untrusted_bases_and_bad_edits(self):
        base = (revision("abc"), "abc")
        for text, previous in [
            ("delta unchanged\n", None),
            ("delta unchanged\n", (base[0], "abcd")),
            (base[0] + " full\nwrong", None),
            (base[0] + ' edits\n[[1,0,"abc"]]', None),
            (base[0] + ' edits\n[[0,0,""]]', base),
            (base[0] + ' edits\n[[1,2,"abc"]]', base),
            (base[0] + ' edits\n[[1,1,"abc"],[1,1,"abc"]]', base),
            (base[0] + ' edits\n[[1,1,"abcd"]]', base),
        ]:
            with self.assertRaises(ValueError):
                reconstruct(text, previous)
