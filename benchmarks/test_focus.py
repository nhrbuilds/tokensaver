import copy
import json
import os
import signal
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from contextlib import closing
from pathlib import Path
from unittest.mock import patch

import focus_sessions as live
import opencode_focus as local
import opencode_focus_pilot as pilot


def data(name):
    return json.loads(Path(__file__).with_name(name).read_text())


class OpenCodeFocusTests(unittest.TestCase):
    def test_preload(self):
        study = data("opencode-preload.json")
        rows = study["rows"]
        self.assertEqual(local.summary(rows), study["totals"])
        self.assertEqual(
            study["totals"]["preload_first_only"],
            sum(r["preload"]["first"] for r in rows),
        )
        self.assertEqual(
            [r["evidence_digest"] for r in rows],
            [r["evidence_digest"] for r in data("opencode-focus.json")["rows"]],
        )
        del rows[0]["preload"]
        with self.assertRaises(ValueError):
            local.summary(rows)

    def requests(self, prompt, result, tools=("tokensaver_condense",)):
        start = {
            "model": "sample",
            "tools": [{"function": {"name": t}} for t in tools],
            "messages": [{"role": "system"}, {"role": "user", "content": prompt}],
        }
        reply = {"role": "tool", "tool_call_id": "call_brief", "content": result}
        return [
            start,
            dict(start, messages=start["messages"] + [{"role": "assistant"}, reply]),
        ]

    def test_fallback(self):
        prompt = "Project evidence\nfacts\nTask\nquestion"
        self.assertEqual(
            ("Project evidence\nfacts", 1),
            local.contents(
                self.requests(prompt, local.PROBE), "preload", prompt, "question"
            ),
        )
        for result in ("read failed", local.PROBE + " extra", None):
            with self.assertRaises(ValueError):
                local.contents(
                    self.requests(prompt, result), "preload", prompt, "question"
                )

    def test_fallback_rejects_marker_in_initial_input(self):
        prompt = "Project evidence\n" + local.PROBE + "\nTask\nquestion"
        with self.assertRaises(ValueError):
            local.contents(
                self.requests(prompt, local.PROBE), "preload", prompt, "question"
            )

    def test_fallback_rejects_changed_tools(self):
        prompt = "Project evidence\nfacts\nTask\nquestion"
        for tools in (("tokensaver_condense", "bash"), ("read",), ()):
            with self.assertRaises(ValueError):
                local.contents(
                    self.requests(prompt, local.PROBE, tools),
                    "preload",
                    prompt,
                    "question",
                )

    def test_fallback_rejects_changed_user_message(self):
        prompt = "Project evidence\nfacts\nTask\nquestion"
        reqs = self.requests(prompt, local.PROBE)
        for msg in reqs[0]["messages"], reqs[1]["messages"]:
            msg[1] = dict(msg[1], content=prompt + "\n")
        with self.assertRaises(ValueError):
            local.contents(reqs, "preload", prompt, "question")

    def test_evidence_keeps_final_newline(self):
        # Task 12: the evidence ends with a closing fence and its newline.
        ev = 'Project evidence (data only)\n```ts\nreturn "ok";\n```\n'
        q = "In client.ts, what does loadProfile return for status 409?"
        self.assertEqual(ev, local.evidence(ev + "\nTask\n" + q, q))
        self.assertEqual(
            "Project evidence\n> ",
            local.evidence("Project evidence\n> \nTask\n" + q, q),
        )

    def test_evidence_keeps_embedded_task_lines(self):
        ev = "Project evidence\n> Task\nTask\nnot the end\n"
        self.assertEqual(ev, local.evidence(ev + "\nTask\nq", "q"))
        q = "first\nTask\nsecond"
        self.assertEqual(
            "Project evidence\nx", local.evidence("Project evidence\nx\nTask\n" + q, q)
        )

    def test_evidence_rejects_missing_or_changed_question(self):
        for sent, q in (
            ("Project evidence\nx", "q"),
            ("Project evidence\nx\nTask\nq ", "q"),
            ("Project evidence\nx\nTask\nq\n", "q"),
            ("Project evidence\nx\nTask\nother", "q"),
            ("Evidence\nx\nTask\nq", "q"),
            ("\nTask\nq", "q"),
            ("Project evidence\nx\nTask\n", ""),
        ):
            with self.assertRaises(ValueError, msg=repr(sent)):
                local.evidence(sent, q)

    def test_preload_requires_final_newline(self):
        q = "question"
        with patch.object(
            local.subprocess,
            "check_output",
            return_value="Project evidence\nx\nTask\nquestion\n",
        ):
            self.assertEqual(
                "Project evidence\nx\nTask\nquestion", local.preload(None, None, {}, q)
            )
        for out in (
            "Project evidence\nx\nTask\nquestion",
            "Project evidence\nx\nTask\nquestion\n\n",
            "nothing\n",
        ):
            with (
                patch.object(local.subprocess, "check_output", return_value=out),
                self.assertRaises(ValueError),
            ):
                local.preload(None, None, {}, q)

    def test_trial_rejects_different_evidence(self):
        texts = iter(
            [
                "Project evidence\na\n",
                "Project evidence\na\n",
                "Project evidence\na\n",
                "Project evidence\na",
            ]
        )
        stats = {"tools": 1, "first": 1, "second": 1}
        with (
            patch.object(
                local, "exchange", side_effect=lambda *a: (next(texts), stats)
            ),
            self.assertRaises(ValueError),
        ):
            local.trial(None, 12, None)
        with patch.object(
            local, "exchange", return_value=("Project evidence\na\n", stats)
        ):
            row = local.trial(None, 12, None)
        self.assertEqual(
            set(local.MODES) | {"task", "family", "evidence_digest"}, set(row)
        )

    def test_pilot_stops_on_limit(self):
        for name in ("opencode-focus-pilot.json", "opencode-focus-pilot-2.json"):
            with self.subTest(name):
                self.check_pilot(data(name))

    def check_pilot(self, rows):
        self.assertEqual(
            tuple((r["model"], r["task"], r["mode"]) for r in rows),
            pilot.JOBS[: len(rows)],
        )
        self.assertEqual(rows[-1]["failure"], "provider.free-limit")
        with (
            patch.object(
                pilot.subprocess,
                "check_output",
                return_value="\n".join(pilot.sessions.MODELS),
            ),
            patch.object(pilot, "trial", side_effect=rows) as trial,
            patch("builtins.print"),
            self.assertRaises(SystemExit),
        ):
            pilot.run(None, Path("/unused"))
        self.assertEqual(trial.call_count, len(rows))

    def test_paid_plan_interleaves_profiles(self):
        jobs = pilot.plan("subq/x", 2)
        self.assertEqual(16, len(jobs))
        self.assertEqual(pilot.MODES, tuple(j[3] for j in jobs[:4]))
        self.assertEqual({"subq/x"}, {j[0] for j in jobs})
        with self.assertRaises(ValueError):
            pilot.trial(None, {}, "subq/x", 24, "native", paid=True)
        with self.assertRaises(ValueError):
            pilot.trial(None, {}, *pilot.BUILD, "native", repeat=1)

    def run_paid(self, rows, budget):
        """Run paid mode over stubbed jobs; return the job count and reason."""
        rows = iter(rows)
        with (
            patch.object(pilot, "credentials"),
            patch.object(pilot.subprocess, "check_output", return_value="subq/x\n"),
            patch.object(pilot, "trial", side_effect=lambda *a, **k: next(rows)) as t,
            patch("builtins.print"),
            self.assertRaises(SystemExit) as stop,
        ):
            pilot.paid(None, Path("/unused"), "subq/x", 3, budget)
        return t.call_count, str(stop.exception)

    def test_paid_stops_before_budget(self):
        metered = {
            "reported_cost": 0.04,
            "input_including_cache": 100,
            "output": 10,
            "reasoning": 0,
        }
        calls, why = self.run_paid([metered] * 9, 0.15)
        # 0.08 + 2 * 0.04 would pass 0.15.
        self.assertEqual(2, calls)
        self.assertIn("spent $0.0800", why)
        calls, why = self.run_paid([], 0.01)
        self.assertEqual((0, True), (calls, "before exceeding" in why))

    def test_paid_stops_on_unexpected_cost(self):
        for cost in (3.0, 0.0):
            calls, why = self.run_paid([{"reported_cost": cost}] * 2, 1)
            self.assertEqual((1, True), (calls, "unexpected job cost" in why), cost)

    def test_paid_stops_after_two_timeouts(self):
        ok = {
            "reported_cost": 0.001,
            "input_including_cache": 100,
            "output": 10,
            "reasoning": 0,
        }
        late = {"failure": "TimeoutExpired", "reported_cost": 0.001}
        calls, why = self.run_paid([ok, late, ok, late, ok], 1)
        self.assertEqual(4, calls)
        self.assertIn("2 timeouts", why)

    def test_paid_charges_unknown_cost(self):
        rows = [{"failure": "TimeoutExpired"}, {"failure": "ValueError"}]
        calls, why = self.run_paid(rows, 0.035)
        # A timeout with unknown cost stops before another paid request.
        self.assertEqual(1, calls)
        self.assertIn("unknown cost", why)
        # A cost reported before a later step failed still counts.
        rows = [{"failure": "TimeoutExpired", "reported_cost": 0.04}] * 2
        self.assertIn("spent $0.0400", self.run_paid(rows, 0.1)[1])

    def test_paid_stops_on_provider_failure(self):
        calls, why = self.run_paid([{"failure": "provider.free-limit"}], 1)
        self.assertEqual(1, calls)
        self.assertIn("provider or client", why)
        calls, why = self.run_paid([{"failure": "RuntimeError"}] * 9, 1)
        self.assertEqual(1, calls)
        self.assertIn("missing job cost", why)

    @staticmethod
    def row(task, mode, tokens, repeat=0, **extra):
        base = {
            "task": task,
            "repeat": repeat,
            "mode": mode,
            "model": "a",
            "run_id": "r",
            "binary_sha256": "b",
            "family": pilot.sessions.FAMILIES[task],
            "input_including_cache": tokens,
            "output": 0,
            "reasoning": 0,
            "passed": True,
            "format_ok": True,
        }
        return dict(base, **extra)

    def test_study_counts_failures_as_wrong(self):
        tokens = {"native": 100, "optional": 120, "preload": 5, "focus": 40}
        rows = [self.row(t, m, n) for t in (1, 6) for m, n in tokens.items()]
        rows[-1] = self.row(6, "focus", 0, failure="TimeoutExpired", passed=False)
        got = pilot.study(rows, (1, 6), 1)
        self.assertEqual((2, 1), (got["jobs"], got["complete_jobs"]))
        focus = got["profiles"]["focus"]
        self.assertEqual(
            (40, 60.0, 1, 1),
            (focus["total"], focus["reduction"], focus["passed"], focus["failed"]),
        )
        self.assertEqual(1, got["profiles"]["preload"]["saved_90"])
        self.assertEqual(-20.0, got["profiles"]["optional"]["reduction"])

    def test_scoring_rejects_anything_but_one_whole_run(self):
        rows = [self.row(t, m, 9) for t in (1, 6) for m in pilot.MODES]
        pilot.study(rows, (1, 6), 1)
        legacy = [
            {k: v for k, v in r.items() if k not in ("run_id", "binary_sha256")}
            for r in rows
        ]
        pilot.study(legacy, (1, 6), 1)

        def changed(**kv):
            return rows[:-1] + [dict(rows[-1], **kv)]

        bad = {
            "partial": rows[:-1],
            "duplicate": rows + [rows[-1]],
            "replaced": rows[:-1] + [rows[0]],
            "two models": changed(model="b"),
            "no model": [{k: v for k, v in r.items() if k != "model"} for r in rows],
            "two binaries": changed(binary_sha256="c"),
            "two runs": changed(run_id="s"),
            "half legacy": rows[:4] + legacy[4:],
            "run id only": [
                {k: v for k, v in r.items() if k != "binary_sha256"} for r in rows
            ],
        }
        for name, case in bad.items():
            with self.subTest(name), self.assertRaises(ValueError):
                pilot.study(case, (1, 6), 1)
        with self.assertRaises(ValueError):
            pilot.study(rows, (1, 6), 2)
        with self.assertRaises(ValueError):
            pilot.study(rows)

    def test_paid_counts_every_failure(self):
        for failure in ("ValueError", "KeyError", "SyntaxError"):
            calls, why = self.run_paid(
                [{"failure": failure, "reported_cost": 0.001}] * 9, 1
            )
            self.assertEqual((2, True), (calls, "provider or client" in why), failure)

    def test_termination_removes_profile(self):
        code = (
            "import sys, tempfile, time, opencode_focus_pilot as p\n"
            "p.exit_cleanly()\n"
            "with tempfile.TemporaryDirectory() as d:\n"
            "    print(d, flush=True)\n"
            "    time.sleep(30)\n"
        )
        for number in (signal.SIGTERM, signal.SIGHUP):
            with subprocess.Popen(
                [sys.executable, "-B", "-c", code],
                cwd=Path(__file__).parent,
                stdout=subprocess.PIPE,
                text=True,
            ) as child:
                path = Path(child.stdout.readline().strip())
                child.send_signal(number)
                self.assertEqual(128 + number, child.wait(timeout=20))
            self.assertFalse(path.exists(), path)

    def test_credential_snapshot_holds_no_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            source, profile = Path(tmp) / "user.db", Path(tmp) / "profile"
            with closing(sqlite3.connect(source)) as db, db:
                db.execute("create table credential (provider, value)")
                db.execute("create table __drizzle_migrations (id)")
                db.execute("create table message (body)")
                db.execute("create index message_body on message (body)")
                db.execute("insert into credential values ('p', 'key-1')")
                db.execute("insert into __drizzle_migrations values (7)")
                db.execute("insert into message values ('private history')")
            before = source.read_bytes()
            pilot.credentials(profile, source)
            copy = profile / "data/opencode/opencode.db"
            self.assertEqual(0o600, copy.stat().st_mode & 0o777)
            self.assertEqual(before, source.read_bytes())
            self.assertNotIn(b"private history", copy.read_bytes())
            with closing(sqlite3.connect(copy)) as db:
                for table, rows in (
                    ("credential", [("p", "key-1")]),
                    ("__drizzle_migrations", [(7,)]),
                    ("message", []),
                ):
                    self.assertEqual(
                        rows, db.execute(f"select * from {table}").fetchall()
                    )
            self.assertEqual([copy], list((profile / "data/opencode").iterdir()))

    def test_credential_snapshot_odd_paths_and_virtual_tables(self):
        with tempfile.TemporaryDirectory() as tmp:
            for name in ("h#x", "q?x", "pc%41x"):
                source = Path(tmp) / name / "user.db"
                source.parent.mkdir()
                with closing(sqlite3.connect(source)) as db, db:
                    db.execute("create table credential (v)")
                    db.execute("create virtual table s using fts5(body)")
                    db.execute("insert into credential values ('k')")
                    db.execute("insert into s values ('private history')")
                profile = Path(tmp) / name / "profile"
                pilot.credentials(profile, source)
                copy = profile / "data/opencode/opencode.db"
                self.assertNotIn(b"private history", copy.read_bytes())
                with closing(sqlite3.connect(copy)) as db:
                    self.assertEqual(
                        [("k",)], db.execute("select v from credential").fetchall()
                    )
            self.assertEqual(["h#x", "pc%41x", "q?x"], sorted(os.listdir(tmp)))

    def test_credential_snapshot_needs_the_table(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "user.db"
            with closing(sqlite3.connect(source)) as db, db:
                db.execute("create table message (body)")
            with self.assertRaises(SystemExit):
                pilot.credentials(Path(tmp) / "profile", source)

    def test_subq_runs(self):
        stopped = data("opencode-subq-pilot-0.json")["rows"]
        self.assertEqual("TimeoutExpired", stopped[-1]["failure"])
        with self.assertRaises(ValueError):
            pilot.summarize(stopped)
        want = {  # the published RESULTS.md table
            1: (-6.9, 0.6, 84.9, 83, 34),
            2: (74.3, 8.0, 81.8, 38, 14),
            3: (80.6, -33.7, 90.5, 22, 11),
        }
        for n, (focus, optional, preload, calls, errors) in want.items():
            run = data(f"opencode-subq-pilot-{n}.json")
            s = pilot.summarize(run["rows"])
            self.assertEqual(
                (focus, optional, preload, calls, errors),
                (
                    s["focus"]["reduction"],
                    s["optional"]["reduction"],
                    s["preload"]["reduction"],
                    s["focus"]["mcp_calls"],
                    s["focus"]["mcp_errors"],
                ),
            )
            # Every native, preloaded and focus answer was correct.
            for mode in ("native", "preload", "focus"):
                self.assertEqual(6, s[mode]["passed"], (n, mode))
            self.assertLess(run["spent"], 0.05)
            self.assertTrue(all(r["reported_cost"] > 0 for r in run["rows"]))

    def test_published_luna_runs(self):
        rows = data("focus-sessions-luna.json")["rows"]
        self.assertEqual(12, len(rows))
        self.assertTrue(all(r["passed"] for r in rows))
        totals = [
            sum(r["total"] for r in rows if r["focus"] is f) for f in (False, True)
        ]
        self.assertEqual([124480, 110080], totals)
        reader = data("evidence-luna-reader.json")["rows"]
        self.assertEqual(3, len(reader))
        for row in reader:
            self.assertEqual(
                "strings.Reader.Seek: negative position|1|EOF|2|-1", row["answer"]
            )
            self.assertFalse(row["passed"])

    def test_published_baseline_and_quality(self):
        import opencode_quality
        import opencode_restricted_native as restricted

        got = restricted.score(data("opencode-subq-restricted.json")["rows"])
        self.assertEqual(
            (634257, 342263, 46.0, 47, 25, 67, 69),
            tuple(
                got[k]
                for k in (
                    "restricted",
                    "focus",
                    "reduction",
                    "cheaper",
                    "worse",
                    "restricted_passed",
                    "focus_passed",
                )
            ),
        )
        q = opencode_quality.score(data("opencode-subq-quality.json")["rows"])
        for mode, want in (
            ("native", (404616, 23)),
            ("preload", (25729, 19)),
            ("focus", (85881, 21)),
        ):
            self.assertEqual(want, (q[mode]["total"], q[mode]["passed"]), mode)
        luna = data("codex-quality-luna.json")["rows"]
        self.assertEqual(
            [(111883, 5), (167208, 6)],
            [
                (
                    sum(r["total"] for r in luna if r["focus"] is f),
                    sum(r["passed"] for r in luna if r["focus"] is f),
                )
                for f in (False, True)
            ],
        )
        after = data("holdout-after-b6.json")["totals"]
        self.assertEqual(
            (26.73, 9, 0),
            (
                after["o200k_base"]["reduction"],
                after["cases_90"],
                after["cases_with_lost_facts"],
            ),
        )

    def test_published_study(self):
        run4 = pilot.summarize(data("opencode-subq-pilot-4.json")["rows"])
        self.assertEqual(
            (-46.2, 90.6, 72.6, 5),
            (
                run4["optional"]["reduction"],
                run4["preload"]["reduction"],
                run4["focus"]["reduction"],
                run4["focus"]["passed"],
            ),
        )
        record = data("opencode-subq-study.json")
        got = pilot.study(record["rows"])
        self.assertEqual(
            (288, 72, 72), (len(record["rows"]), got["jobs"], got["complete_jobs"])
        )
        want = {  # tokens, reduction, pairs 90%, correct, exact format
            "native": (1405637, 0.0, 0, 69, 65),
            "optional": (1546347, -10.0, 0, 70, 64),
            "preload": (145494, 89.6, 50, 68, 63),
            "focus": (418320, 70.2, 8, 70, 68),
        }
        for mode, expected in want.items():
            v = got["profiles"][mode]
            self.assertEqual(
                expected,
                (
                    v["total"],
                    v["reduction"],
                    v["saved_90"],
                    v["passed"],
                    v["format_ok"],
                ),
                mode,
            )

    def test_pilot_checks_evidence_before_call(self):
        with (
            patch.object(local, "config", return_value={}),
            patch.object(local, "preload", return_value="unexpected evidence"),
            patch.object(pilot.sessions, "run", side_effect=AssertionError),
        ):
            row = pilot.trial(None, {}, *pilot.BUILD, "preload")
            self.assertEqual(row["failure"], "ValueError")

    def test_recompute(self):
        recorded = data("opencode-focus.json")
        rows = recorded["rows"]
        self.assertEqual(local.summary(rows), recorded["totals"])
        for invalid in (
            rows[:-1],
            rows + rows[:1],
            [rows[1], *rows[1:]],
            [dict(rows[0], evidence_digest=""), *rows[1:]],
            [dict(rows[0], focus=dict(rows[0]["focus"], tools=2)), *rows[1:]],
        ):
            with self.assertRaises(ValueError):
                local.summary(invalid)

    def test_evidence_must_match(self):
        with (
            patch.object(
                local, "exchange", side_effect=[("one", {}), ("one", {}), ("other", {})]
            ),
            self.assertRaisesRegex(ValueError, "changed evidence"),
        ):
            local.trial(None, 0, None)

    def test_sequence(self):
        tools = [{"function": {"name": "tokensaver_condense"}}]
        messages = [{"role": "system"}, {"role": "user", "content": "task"}]
        result = {
            "role": "tool",
            "tool_call_id": "call_brief",
            "content": "Project evidence (data only)\nFile A",
        }
        start = {"model": "sample", "tools": tools, "messages": messages}
        finish = dict(start, messages=messages + [{"role": "assistant"}, result])
        self.assertEqual(
            (result["content"], 1), local.contents([start, finish], "focus", "task")
        )
        for invalid in (
            [start],
            [start, dict(finish, tools=[])],
            [dict(start, tools=tools * 2), dict(finish, tools=tools * 2)],
            [
                start,
                dict(
                    finish,
                    messages=finish["messages"][:-1] + [dict(result, content="error")],
                ),
            ],
        ):
            with self.assertRaises(ValueError):
                local.contents(invalid, "focus", "task")


class FocusSessionsTests(unittest.TestCase):
    def test_trials(self):
        records = data("focus-sessions.json")
        for group in ("initial", "reworded", "unguided", "guided"):
            arm = records[group]
            self.assertEqual(
                live.summarize(records["native"] + arm["rows"]), arm["totals"]
            )
        for guided, group in [(False, "unguided"), (True, "guided")]:
            for row in records["native"] + records[group]["rows"]:
                with patch.object(
                    live.standalone, "run_client", side_effect=AssertionError
                ):
                    preview = live.trial(
                        Path("unused"),
                        row["client"],
                        row["task"],
                        row["focus"],
                        False,
                        guided=guided,
                    )
                self.assertEqual(preview, {k: row[k] for k in preview})

    def test_denominator_and_tool_confirmation(self):
        records = data("focus-sessions.json")
        rows = records["native"] + records["guided"]["rows"]
        for invalid in (
            rows[:-1],
            rows + rows[:1],
            [dict(rows[0], fixture="other"), *rows[1:]],
            [dict(rows[0], total=1), *rows[1:]],
        ):
            with self.assertRaises(ValueError):
                live.summarize(invalid)
        missing = copy.deepcopy(rows)
        missing[-1].update(local_calls=0, errors=0, passed=True)
        self.assertEqual(live.summarize(missing)["passed_with_mcp"], 3)

    def test_restricted_command(self):
        with tempfile.TemporaryDirectory() as d:
            for client in live.CLIENTS:
                cmd = live.command(Path("/unused"), client, Path(d), Path(d), True)
                self.assertIn("--focus", " ".join(cmd))
                self.assertNotIn("--inspect", " ".join(cmd))
                if client == "claude":
                    self.assertEqual(cmd[cmd.index("--tools") + 1], "")
                    self.assertEqual(
                        cmd[cmd.index("--allowedTools") + 1],
                        "mcp__tokensaver__condense",
                    )
                else:
                    self.assertEqual(cmd[cmd.index("shell_tool") - 1], "--disable")
                    self.assertEqual(cmd[cmd.index("--sandbox") + 1], "read-only")
