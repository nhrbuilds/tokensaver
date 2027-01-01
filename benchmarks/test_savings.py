import unittest

import savings


class SavingsFormulaTests(unittest.TestCase):
    def test_aggregate_and_per_task(self):
        self.assertEqual(90.0, savings.aggregate(1000, 100))
        self.assertEqual(0.0, savings.aggregate(1000, 1000))
        self.assertEqual(-50.0, savings.aggregate(1000, 1500))
        self.assertEqual(61.72, round(savings.aggregate(999563, 382680), 2))
        self.assertEqual(61.72, round(savings.per_task(999563, 382680), 2))

    def test_median_is_not_a_ratio_of_sums(self):
        pairs = [(100, 10), (100, 95), (1_000_000, 1)]
        rates = [savings.per_task(a, b) for a, b in pairs]
        self.assertEqual(90.0, savings.median_savings(pairs))
        aggregate = savings.aggregate(sum(a for a, _ in pairs), sum(b for _, b in pairs))
        self.assertGreater(aggregate, 99.0)
        self.assertNotEqual(aggregate, savings.median_savings(pairs))
        self.assertEqual(90.0, rates[0])

    def test_frequencies_use_their_own_denominators(self):
        self.assertEqual(30.0, savings.high_saving_frequency(3, 10))
        self.assertEqual(0.0, savings.high_saving_frequency(0, 24))
        self.assertEqual(5.0, savings.accuracy_regression_rate(1, 20))
        self.assertEqual(0.0, savings.accuracy_regression_rate(0, 21))
        self.assertEqual(8.33, round(savings.negative_saving_frequency(2, 24), 2))

    def test_theoretical_ceiling(self):
        self.assertEqual(90.0, savings.theoretical_ceiling(1000, 100))
        self.assertEqual(100.0, savings.theoretical_ceiling(1000, 0))
        self.assertEqual(75.0, savings.theoretical_ceiling(1000, 250))
        self.assertEqual(0.0, savings.theoretical_ceiling(1000, 1000))

    def test_invalid_inputs_raise_instead_of_inventing_a_value(self):
        for call in (
            lambda: savings.aggregate(0, 0),
            lambda: savings.aggregate(-5, 1),
            lambda: savings.aggregate(10, -1),
            lambda: savings.median_savings([]),
            lambda: savings.high_saving_frequency(11, 10),
            lambda: savings.high_saving_frequency(-1, 10),
            lambda: savings.high_saving_frequency(1, 0),
            lambda: savings.accuracy_regression_rate(6, 5),
            lambda: savings.accuracy_regression_rate(1, 0),
            lambda: savings.negative_saving_frequency(3, 2),
            lambda: savings.negative_saving_frequency(1, 0),
            lambda: savings.theoretical_ceiling(0, 0),
            lambda: savings.theoretical_ceiling(100, 101),
            lambda: savings.theoretical_ceiling(100, -1),
        ):
            with self.assertRaises(ValueError):
                call()


if __name__ == "__main__":
    unittest.main()
