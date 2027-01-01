import json
import unittest
from pathlib import Path

import check_replay as checks
from delta_replay import revision


class CommandRechecks(unittest.TestCase):
    def test_exact_body_and_refresh(self):
        tag = "check:" + "A" * 43
        raw = "a\nb\n"
        normal = "matches\ntokensaver recall 0123456789ab\n"
        state, kind = checks.reconstruct(None, raw, normal, tag + "\n" + normal, 0)
        self.assertEqual(kind, "full")
        hit = "check unchanged\ntokensaver recall abcdef123456\n"
        self.assertEqual(
            checks.reconstruct(state, raw, normal, hit, 0), (state, "unchanged")
        )
        for trial in (
            (None, raw, normal, hit, 0),
            (state, "a\nc\n", normal, hit, 0),
            (state, raw, "other", hit, 0),
            (state, raw, normal, hit, 1),
            (state, raw, normal, "check unchanged\n", 0),
            (state, raw, normal, tag + "\n" + "different", 0),
        ):
            with self.assertRaises(ValueError):
                checks.reconstruct(*trial)
        self.assertEqual(
            checks.reconstruct(state, raw, normal, "check unavailable\n" + normal, 1),
            (None, "unavailable"),
        )

    def test_verify_command_delta(self):
        raw = "row one\nrow two\n"
        now = "row one\nother\n"
        first, kind = checks.verify_delta(
            None, raw, raw, revision(raw) + " full\n" + raw, 0
        )
        self.assertEqual(kind, "full")
        patch = revision(now) + ' edits\n[[2,1,"other\\n"]]'
        new, kind = checks.verify_delta(first, now, now, patch, 0)
        self.assertEqual(kind, "edits")
        self.assertEqual(new[1], now)
        for attempt in (
            (None, now, now, patch, 0),
            (first, now, now, patch, 1),
            (first, now, raw, "delta unchanged\n", 0),
            (first, raw, raw, patch, 0),
        ):
            with self.assertRaises(ValueError):
                checks.verify_delta(*attempt)

    def test_all_results_and_totals(self):
        saved = json.loads(Path(__file__).with_name("check-replay.json").read_text())
        self.assertEqual(saved["commands"], checks.COMMANDS)
        self.assertEqual(saved["revisions"][-1], checks.END)
        self.assertEqual(len(set(saved["revisions"])), 12)
        self.assertEqual(len(saved["raw_sha256"]), 144)
        all_rows = []
        for arm, entries in saved["rows"].items():
            channel, mode = arm.split("-")
            self.assertEqual(len(entries), 144)
            previous = {}
            for n, record in enumerate(entries):
                r = dict(zip(saved["fields"], record, strict=True))
                step, idx = divmod(n, 12)
                self.assertEqual((step, idx), (r["step"], r["command"]))
                digest = saved["raw_sha256"][f"{step}/{idx}"]
                self.assertRegex(digest, r"^[0-9a-f]{64}$")
                if r["status"] == "unchanged":
                    self.assertEqual(r["exit"], 0)
                    self.assertEqual(previous[idx], digest)
                if r["status"] == "edits":
                    self.assertEqual(mode, "delta")
                    self.assertIn(idx, previous)
                if r["status"] == "unavailable":
                    previous.pop(idx, None)
                else:
                    previous[idx] = digest
                all_rows.append(dict(r, channel=channel, mode=mode, raw_digest=digest))
        self.assertEqual(len(all_rows), 576)
        self.assertEqual(checks.report(saved["revisions"], all_rows), saved)
