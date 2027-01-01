import tempfile
import unittest
from pathlib import Path

import opencode_quality as q


class QualityTaskTests(unittest.TestCase):
    def test_expected_answers(self):
        want = {
            0: "5,7|9,2|3",
            1: "yes,no,yes,yes,no,yes|0",
            2: "0|12|16|too heavy for remote|5",
            3: "deny|challenge|allow|deny|allow",
            4: "6|E12,E40,E77|1031,1388,1871",
            5: "7|m01.py,m07.py,m13.py,m19.py,m25.py,m31.py,m37.py",
            6: "90",
            7: "3,12",
        }
        for i in q.TASKS:
            with self.subTest(i), tempfile.TemporaryDirectory() as tmp:
                question, answer = q.task(Path(tmp), i)
                self.assertEqual(want[i], answer)
                self.assertNotIn(answer, question)

    def test_correct_needs_the_exact_value(self):
        self.assertTrue(q.correct("The jobs:\n6|E12|1,2", "6|E12|1,2"))
        self.assertTrue(q.correct("too heavy for remote | 5", "too heavy for remote|5"))
        for wrong in ("6|E12|1,2,3", "6|E12|1", "answer is 6|E12|1,2 maybe", ""):
            self.assertFalse(q.correct(wrong, "6|E12|1,2"), wrong)


if __name__ == "__main__":
    unittest.main()
