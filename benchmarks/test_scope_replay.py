import json
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import scope_groups
import scope_replay as replay


class ScopeReplayTests(unittest.TestCase):
    def test_pinned_reports_charge_fallbacks_and_retries(self):
        for mode in ("default", "retry"):
            report = json.loads(
                Path(__file__).with_name(f"scope-{mode}.json").read_text()
            )
            self.assertEqual(report["questions"], 200)
            self.assertEqual(report["revision"], replay.src.REV)
            self.assertEqual(report["retry"], mode == "retry")
            self.assertEqual(report["source_verified"], 200 if mode == "retry" else 158)
            self.assertEqual(
                report.get("source_retries", 0), 42 if mode == "retry" else 0
            )
            for arm in ("source", "refs"):
                self.assertEqual(report[arm + "_incomplete"], 0)
                self.assertEqual(
                    report[arm + "_verified"] + report[arm + "_refused"], 200
                )
                self.assertEqual(
                    report[arm + "_fallback_tokens"] > 0, mode == "default"
                )
            for baseline in ("full", "refs_plus_functions", "refs_plus_context"):
                saved = 100 * (
                    1 - report["source_tokens"] / report[baseline + "_tokens"]
                )
                self.assertAlmostEqual(
                    saved, report[baseline + "_saved_percent"], places=2
                )

    def test_groups_are_bounded_and_deduplicated_per_function(self):
        words = [f"failure {n}" for n in range(11)]
        text = "\n".join(f'errors.New("{w}")' for w in [words[0], *words])
        targets = {("a.go", "run"): [(0, len(text))]}
        self.assertEqual(
            list(scope_groups.groups({"a.go": text}, targets)), [words[:8], words[8:]]
        )
        result = json.loads(Path(__file__).with_name("scope-groups.json").read_text())
        self.assertEqual(result["groups"], 63)
        self.assertEqual(result["questions"], 212)
        self.assertEqual(result["grouped_verified"], result["separate_verified"])
        self.assertEqual(
            result["grouped_verified"] + result["grouped_refused"], result["groups"]
        )
        self.assertLess(result["grouped_tokens"], result["separate_tokens"])

    def test_ast_doc_and_physical_byte_positions(self):
        text = (
            "package example\n// unrelated\n\n"
            "// Café: hit here\n// more docs\n"
            "func (v value) Run() {\n\tprintln(1)\n}\n"
            "func Run() {}\n"
        )
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "internal").mkdir()
            (root / "internal/a.go").write_text(text)
            targets = replay.src.queries(root)
        path = "internal/a.go"
        indexed = replay.index({path: text}, targets)
        hits, functions, required = replay.oracle(indexed, "hit")
        self.assertEqual(hits, {(path, 4)})
        self.assertEqual(functions, {(path, n) for n in range(4, 9)})
        self.assertEqual(required, functions)
        hits, functions, required = replay.oracle(indexed, "Run")
        self.assertEqual(hits, {(path, 6), (path, 9)})
        self.assertEqual(required, {(path, n) for n in range(4, 10)})

    def test_multiple_occurrences_and_outside_context(self):
        text = "a\nb\nc\nd\nfunc hit() {} // hit\nf\ng\nh\ni\nj\nkhit"
        start = text.index("func")
        files = {"x.go": text}
        targets = {("x.go", "hit"): [(start, text.index("}") + 1)]}
        hits, functions, required = replay.oracle(replay.index(files, targets), "hit")
        self.assertEqual(hits, {("x.go", 5), ("x.go", 11)})
        self.assertEqual(functions, {("x.go", 5)})
        lines = {"x.go": text.splitlines(keepends=True)}
        self.assertEqual(
            replay.expected_source(lines, required),
            '"x.go":3-7\nc\nd\nfunc hit() {} // hit\nf\ng\n"x.go":9-11\ni\nj\nkhit\n',
        )
        self.assertEqual(
            list(replay.blocks(lines, required - hits)),
            [
                ("x.go", 3, 4, "c\nd\n"),
                ("x.go", 6, 7, "f\ng\n"),
                ("x.go", 9, 10, "i\nj\n"),
            ],
        )

    def test_unions_and_default_rows(self):
        files = {"z.go": "zz\nzz\n", "a.go": "z\n\nzz\nz\n"}
        hits, _, required = replay.oracle(replay.index(files, {}), "zz")
        lines = {p: t.splitlines(keepends=True) for p, t in files.items()}
        self.assertEqual(
            replay.expected_source(lines, required),
            '"a.go":1-4\nz\n\nzz\nz\n"z.go":1-2\nzz\nzz\n',
        )
        reply = '"a.go":3: zz\n"z.go":1 in "Z"[1-2]: zz\n  2: zz\n'
        self.assertTrue(replay.verify_refs(reply, lines, hits))
        for mutation in (
            reply.replace("  2:", "  3:"),
            reply.replace("zz", "ZZ", 1),
            reply.partition("  2:")[0],
        ):
            self.assertFalse(replay.verify_refs(mutation, lines, hits))

    def test_selection_is_stable_and_distinct(self):
        targets = {("p.go", f"Func{i}"): [] for i in range(180)}
        text = "\n".join(f'fmt.Errorf("some error {n}: %v", err)' for n in range(93))
        result = list(replay.sample({"p.go": text}, targets))
        self.assertEqual(len({word for _, word in result}), 200)
        self.assertEqual(
            result,
            list(replay.sample({"p.go": text}, dict(reversed(list(targets.items()))))),
        )
        self.assertTrue(all(word in text for kind, word in result if kind == "error"))

    @patch("scope_replay.subprocess.run")
    def test_independent_costs_and_full_fallback(self, run):
        class Encoding:
            encode_ordinary = list

        files = {"a.go": "func Foo() {\n  call()\n}\n"}
        targets = {("a.go", "Foo"): [(0, len(files["a.go"]) - 1)]}
        view = '"a.go":1-3\n' + files["a.go"]
        refs = '"a.go":1 in "Foo"[1-3]: func Foo() {\n'

        def fake(argv, **kwargs):
            self.assertIn(
                argv[1:],
                [
                    ["refs", "--source", "--lang", "go", "--", "Foo"],
                    ["refs", "--lang", "go", "--", "Foo"],
                ],
            )
            return subprocess.CompletedProcess(
                argv, 0, (view if "--source" in argv else refs).encode(), b""
            )

        run.side_effect = fake
        report = replay.measure("bin", Path("."), files, targets, Encoding())
        self.assertEqual(report["source_verified"], 1)
        self.assertEqual(report["missing_function_tokens"], len("  call()\n}\n"))
        self.assertEqual(
            report["refs_plus_functions_tokens"] - report["source_tokens"],
            len(refs) + len("  call()\n}\n") - len(view),
        )
        run.side_effect = [
            subprocess.CompletedProcess(
                [], 0, view.replace("call", "wrong").encode(), b""
            ),
            subprocess.CompletedProcess([], 1, b"", b"budget"),
        ]
        report = replay.measure("bin", Path("."), files, targets, Encoding())
        self.assertEqual(report["source_incomplete"], 1)
        self.assertEqual(report["refs_refused"], 1)
        self.assertEqual(report["source_tokens"], report["full_tokens"] + len(view) + 1)
        self.assertEqual(
            report["refs_plus_functions_tokens"], report["full_tokens"] + len("budget")
        )
        self.assertEqual(report["full_at_least_90"], 0)

        need = subprocess.CompletedProcess(
            [], 1, b"", b"over budget (need 36 chars, 4 lines)\n"
        )
        run.side_effect = [
            need,
            subprocess.CompletedProcess([], 0, view.encode(), b""),
            subprocess.CompletedProcess([], 0, refs.encode(), b""),
        ]
        report = replay.measure(
            "bin", Path("."), files, targets, Encoding(), retry=True
        )
        self.assertEqual(report["source_retries"], 1)
        self.assertEqual(report["source_verified"], 1)
        self.assertGreater(
            report["source_diagnostic_and_retry_tokens"], len(need.stderr)
        )
        self.assertEqual(
            run.call_args_list[-2].args[0][3:7],
            ["--max-chars", "36", "--max-lines", "4"],
        )
