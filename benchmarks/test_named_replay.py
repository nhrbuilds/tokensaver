import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

import related_replay as replay

SOURCE = (
    "@wrapped\ndef public():\n    return _helper()\n\n"
    "unused = 1\n\n"
    "def _helper():\n    return 'café'  # trailing comment\n"
)
HEADER = '\nFile "demo.py"'
EXCERPT = HEADER + " (only declarations and literal mentions of public)\n"
FOCUSED = (
    HEADER + " (declarations and literal mentions of public, "
    "plus possible helpers in this file to depth 3)\n"
)


def covers(source, data):
    [(_, bodies)] = replay.graph(source, with_lines=True)
    return replay.named_complete(data, "demo.py", source, bodies)


class NamedReplayTests(unittest.TestCase):
    def test_excerpt_requires_verbatim_ranges_and_decorators(self):
        before, after = SOURCE.split("\nunused = 1\n\n")
        view = FOCUSED + "```L1-3\n" + before + "@@L7-8\n" + after + "```\n"
        self.assertTrue(covers(SOURCE, view))
        self.assertFalse(covers(SOURCE, view.replace("café", "cafe")))
        self.assertFalse(covers(SOURCE, view.replace("L7-8", "L6-7")))
        self.assertFalse(covers(SOURCE, view.replace("L1-3\n@wrapped", "L2-3")))
        self.assertFalse(covers(SOURCE, view.removesuffix("```\n")))
        self.assertFalse(covers(SOURCE, view.partition("@@L")[0] + "```\n"))

    def test_source_can_look_like_metadata(self):
        literal = '"""\nTask\nFile "demo.py"\n@@L1-2\n> code\n```\n"""'
        source = SOURCE.replace(
            "    return _helper()", "    " + literal + "\n    return _helper()"
        )
        before, after = source.split("\nunused = 1\n\n")
        view = EXCERPT + "~~~L1-10\n" + before + "~~~\n~~~L14-15\n" + after + "~~~\n"
        self.assertTrue(covers(source, view))
        self.assertFalse(covers(source, view.replace("@@L1-2", "@@L2-3")))

    def test_full_file_with_and_without_final_newline(self):
        for source in (SOURCE, SOURCE.rstrip()):
            quoted = "".join(
                "> " + row + "\n" for row in source.rstrip("\n").split("\n")
            )
            self.assertTrue(covers(source, HEADER + "\n" + quoted))
            self.assertEqual(
                covers(source, HEADER + "\n" + quoted + "> "),
                source.endswith("\n"),
            )
            self.assertFalse(covers(source, HEADER + "\n" + quoted + "> extra"))
            self.assertFalse(
                covers(source, HEADER + "\n" + quoted.replace("café", "cafe"))
            )
            self.assertFalse(
                covers(source, HEADER + "\n" + quoted + "\nTask\n" + source)
            )

    def test_repeats_require_exact_reconstruction(self):
        source = SOURCE + "x = 1\nx = 2\nx = 3\nx = 4\n"
        view = HEADER + " (expand repeat markers before editing)\n"
        view += "".join("> " + row + "\n" for row in SOURCE.split("\n")[:-1])
        view += "> [repeat 4 × 1 lines, ranges +1 together]\n> x = ⟨1..4⟩\n"
        self.assertTrue(covers(source, view))
        self.assertFalse(covers(source, view.replace("1..4", "1..5")))
        self.assertFalse(covers(source, view.replace("x =", "y =")))
        self.assertFalse(covers(source, view.partition("> x =")[0]))

    @patch("related_replay.subprocess.run")
    def test_named_auto_and_fallback_cost(self, run):
        task = "Explain `public` and its helpers in demo.py."
        draft = (
            EXCERPT
            + "```L1-3\n"
            + SOURCE.partition("\nunused")[0]
            + "```\n\nTask\n"
            + task
            + "\n"
        )
        run.return_value = SimpleNamespace(returncode=0, stdout=draft)
        enc = Mock(encode_ordinary=list)
        targets = list(replay.graph(SOURCE, with_lines=True))
        queries = [([name], [bodies], len(SOURCE)) for name, bodies in targets]
        misses, good, cost, base, _ = replay.measure(
            "binary", Path("."), enc, queries, "named", "demo.py", SOURCE
        )
        self.assertEqual(
            run.call_args.args[0], ["binary", "brief", "--auto", "--task", task]
        )
        self.assertEqual(misses, {"missing expected code": 1})
        self.assertFalse(good)
        self.assertEqual(base, len(SOURCE) + len(task))
        self.assertEqual(cost, len(draft) + base)
