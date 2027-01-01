"""Checks for the complete preservation cases, their decoders and recording."""

import hashlib
import json
import os
import random
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

import holdout
import holdout_exhaustive as exhaustive
import replay_sources

RECORD = Path(__file__).with_name("holdout-exhaustive-after-fixes.json")


class ExhaustiveHoldoutTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.cases = exhaustive.cases()
        cls.record = json.loads(RECORD.read_text())

    def test_every_decoder_rebuilds_the_raw_capture(self):
        for case in self.cases:
            with self.subTest(case["name"]):
                self.assertEqual({}, exhaustive.check(case, holdout.baseline(case)))

    def test_every_format_has_a_decoder_and_a_case(self):
        self.assertEqual(set(exhaustive.DECODERS), {c["format"] for c in self.cases})

    def test_an_unparsed_line_fails_every_format(self):
        for case in self.cases:
            with self.subTest(case["name"]):
                view = holdout.baseline(case) + "<42 more rows omitted>\n"
                self.assertIn("undecodable", exhaustive.check(case, view))

    def test_a_dropped_repeated_or_moved_match_is_reported(self):
        rng = random.Random(81)
        case = next(c for c in self.cases if c["name"] == "rg-identical-lines")
        lines = case["raw"].splitlines()
        at = rng.randrange(len(lines) - 1)
        moved = lines[:at] + [lines[at + 1], lines[at]] + lines[at + 2 :]
        for changed, key in (
            (lines[:at] + lines[at + 1 :], "missing"),
            (lines[: at + 1] + lines[at:], "unexpected"),
            (moved, "reordered_only"),
        ):
            with self.subTest(key):
                loss = exhaustive.check(case, exhaustive.lines_of(changed))
                self.assertTrue(loss[key])

    def test_shared_cargo_excerpt_stands_for_each_location(self):
        view = "error[E0425]: gone\n--> a.rs:3:1\n--> b.rs:7:1\n@ |     go();\n"
        records = exhaustive.decode("cargo", view)
        self.assertEqual(
            [r for r in records if r[0] == "source"],
            [("source", 3, "    go();"), ("source", 7, "    go();")],
        )

    def test_elided_diff_context_does_not_parse(self):
        view = "diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1,5 +1,5 @@\n a\n-b\n+c\n e\n"
        with self.assertRaisesRegex(exhaustive.Undecodable, "short of its header"):
            exhaustive.decode("diff", view)

    def test_factored_table_columns_and_blank_cells_are_read(self):
        view = "[every row] STATUS: Up 1 hour\nNAMES  PORTS\nweb  -\ndb  5432/tcp\n"
        self.assertEqual(
            [
                ("container", None, None, None, None, "Up 1 hour", "", "web"),
                ("container", None, None, None, None, "Up 1 hour", "5432/tcp", "db"),
            ],
            exhaustive.decode("docker", view),
        )
        with self.assertRaises(exhaustive.Undecodable):
            exhaustive.decode("docker", "[every row] NAMES: web\n" + view)

    def test_reduced_view_needs_its_own_recall_line(self):
        with self.assertRaises(exhaustive.Undecodable):
            exhaustive.decode("grep", "a.py:1:x\n", 0, "0123456789ab")

    def test_recording_matches_the_current_cases(self):
        self.assertEqual(1, self.record["version"])
        rows = self.record["rows"]
        self.assertEqual([c["name"] for c in self.cases], [r["name"] for r in rows])
        for case, row in zip(self.cases, rows):
            with self.subTest(case["name"]):
                expected = "\n".join(exhaustive.canonical(case["expected"]))
                self.assertEqual(
                    row["expected_sha256"],
                    hashlib.sha256(expected.encode()).hexdigest(),
                )
                self.assertEqual(
                    row["sha256"], hashlib.sha256(case["raw"].encode()).hexdigest()
                )
                self.assertEqual(row["complete"], not row["loss"])
        totals = self.record["totals"]
        losses = sum(not r["complete"] for r in rows)
        self.assertEqual(len(rows), totals["cases"])
        self.assertEqual(losses, totals["cases_with_losses"])


    def test_recording_is_bound_to_the_current_sources(self):
        self.assertEqual(replay_sources.digest(), self.record["source_sha256"])

    @unittest.skipUnless(shutil.which("go"), "needs the Go toolchain")
    def test_digest_covers_the_replay_packages(self):
        out = subprocess.run(
            ["go", "list", "-deps", "-f", "{{if not .Standard}}{{.Dir}}{{end}}", "./benchmarks/replay"],
            cwd=replay_sources.ROOT,
            env=dict(os.environ, CGO_ENABLED="0"),
            check=True,
            text=True,
            capture_output=True,
        ).stdout.split()
        local = {
            Path(d).relative_to(replay_sources.ROOT).as_posix()
            for d in out
            if Path(d).is_relative_to(replay_sources.ROOT)
        }
        self.assertLessEqual(local, set(replay_sources.SOURCE_DIRS))

    @unittest.skipUnless(shutil.which("go"), "needs the Go toolchain")
    def test_a_fresh_replay_matches_the_recording(self):
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "replay.exe"
            subprocess.run(
                ["go", "build", "-buildvcs=false", "-o", str(binary), "./benchmarks/replay"],
                cwd=replay_sources.ROOT,
                env=dict(os.environ, CGO_ENABLED="0"),
                check=True,
            )
            rows = exhaustive.evaluate(binary, self.cases)
        self.assertEqual(self.record["rows"], json.loads(json.dumps(rows)))


if __name__ == "__main__":
    unittest.main()
