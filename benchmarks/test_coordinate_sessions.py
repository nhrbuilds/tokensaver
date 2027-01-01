"""Keep incomplete and mismatched measurements out of the comparison."""

import unittest

import coordinate_sessions as study


class CoordinateStudy(unittest.TestCase):
    def test_complete(self):
        result = study.report(study.recorded())
        self.assertEqual(result["pair"]["passed"], 2)
        self.assertEqual(result["trace_attempt"]["passed"], 0)
        self.assertEqual(result["exact"]["passed"], 3)
        for arm in ("initial", "review"):
            self.assertEqual(result[arm]["calls"], 6)
            self.assertEqual(result[arm]["passed"], 4)

    def test_reject_incomplete_or_changed_data(self):
        for arm in study.recorded():
            for field, value in (
                ("fixture", "different"),
                ("total", 1),
                ("tools", ["edit"]),
                ("model", "changed"),
                ("passed", 1),
            ):
                data = study.recorded()
                data[arm][0][field] = value
                with self.subTest(arm=arm, field=field), self.assertRaises(ValueError):
                    study.report(data)
            for length in (0, 2):
                data = study.recorded()
                data[arm][:1] = [data[arm][0]] * length
                with self.assertRaises(ValueError):
                    study.report(data)
