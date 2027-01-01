"""Verify console decoder boundaries, success criteria and complete reporting."""

import json
import unittest
from pathlib import Path

import console_decode
import console_sessions
import pack_replay


def recorded(stem):
    return json.loads(Path(__file__).with_name(stem + ".json").read_text())


class ConsoleTemplatesTests(unittest.TestCase):
    def test_mixed_columns(self):
        body = "[rows 6, substitute columns left to right and advance ranges together]\njob=⟨1⟩ slot=⟨005..010 step +1⟩ zone=⟨20..10 step -2⟩\n"
        body += "\n".join("id" + str(i * i) for i in range(6)) + "\n"
        self.assertEqual(
            list(console_decode.expand(body)),
            [f"job=id{i * i} slot={i + 5:03} zone={20 - 2 * i}" for i in range(6)],
        )
        for old, new in (
            ("010", "011"),
            ("005", "05"),
            ("id1", "id1 extra"),
            ("⟨1⟩", "⟨2⟩"),
        ):
            with self.assertRaises(ValueError):
                list(console_decode.expand(body.replace(old, new, 1)))

    def test_grouped_files(self):
        shared = "[same findings for each file, replace ⟦N⟧ before expanding ranges]\nN=03 lib/a03.ts\nN=04 lib/a04.ts\nN=06 lib/a06.ts\n[findings]\n[repeat 4 × 1 lines, ranges +1 together]\n⟦file⟧(⟨5..8⟩,7) error 'x⟦N⟧'\n"
        self.assertEqual(
            list(console_decode.expand(shared)),
            [
                f"lib/a{n:02}.ts({i},7) error 'x{n:02}'"
                for n in [3, 4, 6]
                for i in range(5, 9)
            ],
        )
        for change in ("N=incorrect", "wrong"):
            with self.assertRaises(ValueError):
                list(console_decode.expand(shared.replace("N=04", change)))

    def test_commits(self):
        view = (
            "[same text after each commit, replace ⟦N⟧]\n"
            + "".join(f"N={v} commit ref{v}\n" for v in range(4))
            + "[shared text]\n\n    release ⟦N⟧\n"
        )
        raw = "\n".join(f"commit ref{v}\n\n    release {v}\n" for v in range(4))
        self.assertEqual(console_decode.expand_commits(view), raw)

    def test_results(self):
        data = recorded("run-templates")
        before = recorded("run-packing-v3")
        self.assertEqual(data["default"], before["default"])
        cases = data["cases"]
        for old, new in zip(before["cases"], cases, strict=True):
            for field in ("file", "raw", "default"):
                self.assertEqual(new[field], old[field])
            self.assertLessEqual(new["opt_in"], old["opt_in"])
            if new["opt_in"] != old["opt_in"]:
                self.assertTrue(new["packed"])
        self.assertEqual(
            data["opt_in"],
            pack_replay.score([r["raw"] for r in cases], [r["opt_in"] for r in cases]),
        )

    def test_live_trials(self):
        rows = recorded("console-sessions")
        expected = [
            (a, m)
            for a in ("codex", "claude")
            for m in ("raw", "default", "templates", "recall")
        ] + [("codex", "review")]
        self.assertCountEqual([(r["agent"], r["mode"]) for r in rows], expected)
        self.assertEqual(len(console_sessions.expected()), 8)
        hashes = {}
        for row in rows:
            self.assertEqual(row["total"], row["input"] + row["output"])
            self.assertEqual(row["passed"], row["fields"] == [True] * 8)
            self.assertTrue(0 <= row["cache_read"] <= row["input"])
            if row["mode"] != "review":
                self.assertEqual(row["tools"], 0)
                self.assertEqual(
                    hashes.setdefault(row["mode"], row["sha256"]), row["sha256"]
                )
        self.assertEqual(sum(row["passed"] for row in rows), 4)
