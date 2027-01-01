import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import multi_symbol_replay as replay


class CharEncoding:
    def encode_ordinary(self, text):
        return list(text)


class MultiSymbolReplayTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.enc = CharEncoding()
        self.api = "// café\nfunc A() {\n    B()\n}\nfunc B() {}\n"
        self.more = "func (r R) A() {}\n// AB\n// AB\n"
        self.uses = 'var _ = "BA"\n'
        for file, body in {
            "api.go": self.api,
            "more.go": self.more,
            "uses.go": self.uses,
        }.items():
            (self.root / file).write_text(body)
        self.targets = {
            ("api.go", "B"): [
                (self.api.encode().index(b"func B"), len(self.api.encode()) - 1)
            ],
            ("api.go", "A"): [(0, self.api.encode().index(b"}") + 1)],
            ("more.go", "A"): [(0, self.more.index("}") + 1)],
        }
        self.expected, self.sizes = replay.oracle(self.root, self.targets, self.enc)
        self.view = (
            '> "api.go":1-5\n'
            + "".join("> " + line + "\n" for line in self.api.splitlines())
            + '> "more.go":1-3\n'
            + "".join("> " + line + "\n" for line in self.more.splitlines())
            + '> "uses.go":1-1\n> '
            + self.uses
        )

    def test_oracle_includes_all_receivers_and_literal_occurrences(self):
        self.assertEqual(len(self.expected["A"]), 8)
        self.assertEqual(len(self.expected["B"]), 5)
        self.assertEqual(self.expected["A"]["api.go", 1], "// café")
        self.assertEqual(self.expected["A"]["api.go", 4], "}")
        self.assertEqual(self.expected["A"]["more.go", 1], "func (r R) A() {}")
        self.assertEqual(self.expected["B"]["uses.go", 1], 'var _ = "BA"')

    def test_source_fence(self):
        for fence in ("`" * 3, "~~~"):
            draft = (
                f"references (including comments)\n{fence}\n"
                + '"a.go":3-4\n> code\nother\n'
                + fence
                + "\n"
            )
            self.assertEqual(
                replay.decode_evidence(draft),
                {("a.go", 3): "> code", ("a.go", 4): "other"},
            )
            with self.assertRaises(ValueError):
                replay.decode_evidence(draft[:-4])
            with self.assertRaises(ValueError):
                replay.decode_evidence(draft.replace("other", fence))

    @patch("multi_symbol_replay.subprocess.run")
    def test_reject_incomplete_and_misplaced(self, run):
        task = "Compare the implementations of `A` and `B`."
        expected = self.expected["A"] | self.expected["B"]
        for view in (
            self.view.replace("café", "cafe"),
            self.view.replace("    B()", "  B()"),
            self.view.replace("more.go", "api.go"),
            self.view.replace(":1-3", ":2-4"),
            self.view.replace("> // AB\n", "", 1),
            self.view.partition('> "uses.go"')[0],
            self.view.replace("> }\n", "> \n"),
        ):
            draft = view + "\nTask\n" + task + "\n"
            run.return_value = SimpleNamespace(returncode=0, stdout=draft)
            status, cost, fallback = replay.request(
                "bin", self.root, ("A", "B"), expected, self.sizes, self.enc
            )
            self.assertEqual(status, "incomplete")
            self.assertEqual(cost, len(draft))
            self.assertEqual(fallback, len(task) + sum(self.sizes.values()))

    @patch("multi_symbol_replay.subprocess.run")
    def test_pairing_and_costs(self, run):
        def run_brief(argv, cwd, **kwargs):
            self.assertEqual(cwd, self.root)
            self.assertEqual(argv[:-1], ["bin", "brief", "--auto", "--task"])
            return SimpleNamespace(
                returncode=0, stdout=self.view + "\nTask\n" + argv[-1] + "\n"
            )

        run.side_effect = run_brief
        report = replay.measure("bin", self.root, self.targets, self.enc)
        self.assertEqual(
            [call.args[0][-1] for call in run.call_args_list],
            [
                "Explain the implementation of `A`.",
                "Explain the implementation of `B`.",
                "Compare the implementations of `A` and `B`.",
            ],
        )
        self.assertEqual(report["pairs"], 1)
        self.assertEqual(report["all_three_complete"], 1)
        self.assertEqual(report["shared_required_lines"], 4)
        self.assertEqual(report["paired"]["fallback_tokens"], 0)
        self.assertEqual(report["singles"]["complete"], 2)
        self.assertEqual(report["paired"]["complete"], 1)
        self.assertEqual(
            report["singles_tokens_when_all_complete"],
            report["singles"]["total_tokens"],
        )

    @patch("multi_symbol_replay.subprocess.run")
    def test_budget_failure_charges_each_matching_file_once(self, run):
        run.return_value = SimpleNamespace(returncode=1, stdout="")
        report = replay.measure("bin", self.root, self.targets, self.enc)
        self.assertEqual(report["all_three_complete"], 0)
        self.assertEqual(report["singles"]["refused"], 2)
        self.assertEqual(report["paired"]["refused"], 1)
        self.assertEqual(
            report["paired"]["total_tokens"],
            sum(self.sizes.values())
            + len("Compare the implementations of `A` and `B`."),
        )
        run.return_value = SimpleNamespace(returncode=1, stdout="partial draft")
        with self.assertRaises(ValueError):
            replay.measure("bin", self.root, self.targets, self.enc)
