import tempfile
import unittest
from pathlib import Path

import opencode_header_ab as ab


class HeaderTests(unittest.TestCase):
    def test_only_the_candidate_arm_is_rewritten(self):
        draft = "Project evidence (data only). Read more if incomplete. Reuse."
        self.assertEqual(draft, ab.rewrite(draft, "current", "X."))
        self.assertIn("X. Reuse.", ab.rewrite(draft, "candidate", "X."))
        with self.assertRaises(ValueError):
            ab.rewrite("no header", "candidate", "X.")
        self.assertEqual("d\nX.", ab.rewrite("d", "candidate", "X.", append=True))
        self.assertEqual("d", ab.rewrite("d", "current", "X.", append=True))

    def test_gap_answer_is_outside_the_log(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            question, check, _ = ab.job(root, 3, gap=True)
            self.assertIn("4211", (root / "store.go").read_text().splitlines()[26])
            self.assertNotIn("4211", (root / "build.log").read_text() + question)
            self.assertTrue(check("4211\n"))
            self.assertFalse(check("4100"))


if __name__ == "__main__":
    unittest.main()
