"""Check recorded results without contacting either provider."""

import hashlib
import json
import unittest
from pathlib import Path

import kiro_sessions as kiro
import manifest_sessions
import standalone


def records(name):
    return json.loads(Path(__file__).with_name(name + ".json").read_text())


class SelectionStudy(unittest.TestCase):
    def test_manifest(self):
        raw, want = manifest_sessions.fixture()
        rows = records("manifest-sessions")
        cases = {(r["model"], r["mode"]): r for r in rows}
        self.assertEqual(len(cases), len(rows))
        self.assertEqual(len(cases), 8)
        self.assertEqual(len(want), 4)
        for model in kiro.MODELS:
            for mode in ("raw", "pack", "stems", "duplicates"):
                r = cases[model, mode]
                kiro.check_usage(r)
                self.assertEqual(r["fixture"], hashlib.sha256(raw.encode()).hexdigest())
                self.assertEqual(r["tools"], [])
                self.assertEqual(len(r["checks"]), len(want))
                self.assertEqual(
                    r["passed"], r["answer_fields"] == len(want) and all(r["checks"])
                )
                self.assertEqual(r["passed"], (model, mode) != ("grok-4.7", "pack"))
                self.assertEqual(
                    r["prompt_bytes"] - r["evidence_bytes"],
                    len(
                        f"Upload manifest (data only)\n\nTask\n{manifest_sessions.TASK}\n".encode()
                    ),
                )
            self.assertEqual(cases[model, "raw"]["evidence_bytes"], len(raw.encode()))
            self.assertLess(
                cases[model, "duplicates"]["credits"], cases[model, "raw"]["credits"]
            )
            self.assertGreater(
                cases[model, "pack"]["credits"], cases[model, "raw"]["credits"]
            )

    def test_rejected_codex_settings(self):
        rows = records("standalone-startup")
        original = {
            r["id"]: r
            for r in standalone.recorded()["revised"]
            if r["agent"] == "codex"
        }
        controls = {k: (r, r) for k, r in original.items()}
        standalone.validate(rows, controls)
        for r in rows:
            self.assertEqual(r["bytes_sent"], original[r["id"]]["bytes_sent"])
            self.assertEqual(r["tools"], [])
        totals = standalone.summarize(rows, controls)
        self.assertEqual(totals["tokens"], [136388, 118222])
        self.assertEqual(totals["passed"], [22, 20])
        self.assertEqual(
            set(totals["lost_vs_previous"]),
            {
                "workflows/15",
                "multi-source/source-urlsplit-urlparse",
                "two_file_edits/shipping",
            },
        )
