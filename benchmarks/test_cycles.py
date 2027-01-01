import json
import unittest
from pathlib import Path

import cycle_sessions
import measure
import pack_replay


def recorded(name):
    return json.loads(Path(__file__).with_name(name + ".json").read_text())


class CycleTests(unittest.TestCase):
    def test_independent_expansion(self):
        stream = (
            "prefix\n[cycles 10 × 2 lines, advance together]\n"
            "seq=⟨009..000 step -1⟩\nwait=⟨cycle 0 14 7 right 2⟩\n"
            "suffix\n"
        )
        raw = (
            "prefix\n"
            + "".join(
                f"seq={9 - i:03d}\nwait={(0, 14, 7)[i % 3]:2d}\n" for i in range(10)
            )
            + "suffix\n"
        )
        self.assertEqual("\n".join(measure.expand_cycles(stream)) + "\n", raw)
        for old, new in [
            ("step -1", "step +1"),
            ("cycle 0 14 7", "cycle 0"),
            ("right 2", "right 33"),
            ("cycles 10", "cycles 8"),
            ("cycle 0 14 7", "cycle 0 1 2 3 4 5"),
            ("× 2", "× 1"),
        ]:
            with self.assertRaises(ValueError):
                list(measure.expand_cycles(stream.replace(old, new)))

    def test_command_results(self):
        before = recorded("run-packing")
        after = recorded("run-packing-v3")
        pack = recorded("pack-replay-v3")
        original = recorded("pack-replay-v2")
        for a, b in zip(before["cases"], after["cases"], strict=True):
            for k in ("file", "raw", "default"):
                self.assertEqual(a[k], b[k])
            self.assertLessEqual(b["opt_in"], a["opt_in"])
        for a, b in zip(original["cases"], pack["cases"], strict=True):
            for k in ("file", "original", "sha256"):
                self.assertEqual(a[k], b[k])
            self.assertIsNone(b["refusal"])
            self.assertLessEqual(b["packed"], a["packed"])
        for data, fields in [
            (
                pack,
                [
                    ("cli_output", "original", "packed"),
                    ("mcp_with_fallback", "native", "mcp"),
                ],
            ),
            (
                after,
                [
                    ("default", "raw", "default"),
                    ("opt_in", "raw", "opt_in"),
                    ("increment", "default", "opt_in"),
                ],
            ),
        ]:
            rows = data["cases"]
            self.assertEqual(len(rows), 27)
            for key, src, dst in fields:
                self.assertEqual(
                    data[key],
                    pack_replay.score([r[src] for r in rows], [r[dst] for r in rows]),
                )

    def test_live_pairs(self):
        data = cycle_sessions.recorded()
        self.assertEqual(
            cycle_sessions.summary(data["initial"])["all"]["total"], [86394, 16272]
        )
        final = cycle_sessions.summary(cycle_sessions.final_rows(data))
        self.assertEqual(final["all"]["total"], [86394, 16300])
        self.assertEqual(final["all"]["correct"], [4, 4])
        self.assertEqual(final["all"]["uncached"], [17565, 16300])
        self.assertEqual(final["all"]["reached_90"], 0)
        self.assertLess(final["claude"]["saved_uncached"], 0)
        data["aligned"][0]["fixture"] = "unmatched"
        with self.assertRaises(ValueError):
            cycle_sessions.final_rows(data)
