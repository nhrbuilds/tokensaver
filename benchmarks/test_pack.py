import hashlib
import json
import unittest
from pathlib import Path

import measure
import pack_replay
import pack_sessions

HERE = Path(__file__).resolve().parent


class PackTests(unittest.TestCase):
    def test_steps(self):
        data = "key=007 case=10\nkey=009 case=7\nkey=011 case=4\nkey=013 case=1"
        packed = "[repeat 4 × 1 lines, ranges together]\nkey=⟨007..013 step +2⟩ case=⟨10..1 step -3⟩"
        self.assertEqual(list(measure.expand(packed)), data.splitlines())
        for bad in [
            packed.replace("+2", "+0"),
            packed.replace("013", "13"),
            packed.replace("-3", "+3"),
            packed.replace(" step +2", ""),
            packed.replace("4 ×", "100001 ×"),
        ]:
            with self.assertRaises(ValueError):
                list(measure.expand(bad))

    def test_recorded_replay(self):
        data = json.loads((HERE / "pack-replay.json").read_text())
        rows = data["cases"]
        self.assertEqual(len(rows), 27)
        for (name, body), r in zip(pack_replay.captures(), rows, strict=True):
            self.assertEqual(name, r["file"])
            self.assertEqual(hashlib.sha256(body).hexdigest(), r["sha256"])
            self.assertIsNone(r["refusal"])
        self.assertEqual(sum(r["calls"] for r in rows), 35)
        for key, a, b in (
            ("cli_output", "original", "packed"),
            ("mcp_with_fallback", "native", "mcp"),
        ):
            self.assertEqual(
                data[key], pack_replay.score([r[a] for r in rows], [r[b] for r in rows])
            )
        with self.assertRaises(ValueError):
            pack_replay.score([1], [])

    def test_live_arms(self):
        rows = json.loads((HERE / "pack-sessions.json").read_text())
        self.assertEqual(len(rows), 12)
        by_key = {(r["client"], r["file"], r["mode"]): r for r in rows}
        for name, raw, task, term, want in pack_sessions.fixtures():
            self.assertIn(term, task)
            self.assertEqual(len(want.split("|")), 4)
            for client in pack_sessions.CLIENTS:
                for mode in pack_sessions.MODES:
                    row = by_key[client, name, mode]
                    self.assertEqual(
                        row["sha256"], hashlib.sha256(raw.encode()).hexdigest()
                    )
                    self.assertEqual(row["total"], row["input"] + row["output"])
                    self.assertEqual(row["passed"], row["fields"] == [True] * 4)
                    if mode != "native":
                        self.assertEqual(row["tools"], [])

        def arm(mode):
            sample = [row for row in rows if row["mode"] == mode]
            return sum(row["total"] for row in sample), sum(
                row["passed"] for row in sample
            )

        self.assertEqual(arm("native"), (98349, 3))
        self.assertEqual(arm("pack"), (13973, 3))
        self.assertEqual(arm("keep"), (13984, 4))
