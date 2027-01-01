"""Synthetic tests for the offline section benchmark."""

import io
import json
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest import mock

import sections


class SectionTests(unittest.TestCase):
    def test_normalization(self):
        self.assertEqual(
            sections.normalize_heading("A Café: Foo_bar—Baz!"), "a-café-foo_barbaz"
        )
        self.assertEqual(sections.normalize_heading("A--B / C"), "a--b-c")

    def test_top_level_ranges_and_nested_headings(self):
        source = """# Guide
intro

## First Section
first body
### Child
child body
#### Grandchild
more body
## Second
second body

# End
end body
"""
        found = sections.headings(source)
        self.assertEqual(
            [s.slug for s in found],
            ["guide", "first-section", "child", "grandchild", "second", "end"],
        )
        # Child sections end at the next heading at the same or higher level.
        self.assertEqual(
            source.splitlines()[found[1].line_start : found[1].line_end],
            [
                "## First Section",
                "first body",
                "### Child",
                "child body",
                "#### Grandchild",
                "more body",
            ],
        )
        self.assertEqual(
            source.splitlines()[found[2].line_start : found[2].line_end],
            ["### Child", "child body", "#### Grandchild", "more body"],
        )
        self.assertEqual(
            source.splitlines()[found[3].line_start : found[3].line_end],
            ["#### Grandchild", "more body"],
        )

    def test_ignores_headings_in_quotes_lists_and_fences(self):
        source = """# Real
> ## Quoted
- item
  ## Listed
```md
## Fenced
```
## Next
body
"""
        self.assertEqual([s.slug for s in sections.headings(source)], ["real", "next"])

    def test_empty_anchor_still_closes_parent_and_setext_is_supported(self):
        source = """# Parent
body

## Before
before body

## !!!
inside

## Child
child

Setext title
============
setext body
"""
        found = sections.headings(source)
        self.assertEqual(
            [s.slug for s in found], ["parent", "before", "child", "setext-title"]
        )
        self.assertEqual(
            source.splitlines()[found[1].line_start : found[1].line_end],
            ["## Before", "before body", ""],
        )

    def test_duplicate_slug_is_ambiguous(self):
        found = sections.headings("# A & B\nfirst\n\n# A B\nsecond\n")
        self.assertEqual([s.slug for s in found], ["a-b", "a-b"])
        self.assertTrue(all(s.ambiguous for s in found))

    def test_quote_validation_requires_complete_task_and_body(self):
        task = "Explain guide.md#part"
        expected = "## Part\ntext\n\n### Child\nmore"
        draft = (
            "guide.md#part\n> ## Part\n> text\n> \n> ### Child\n> more\nTask\n"
            + task
            + "\n"
        )
        labeled = 'File "guide.md" (Markdown section, lines 4-8)\n' + draft
        self.assertTrue(sections.usable(labeled, task, expected, 4, 8))
        self.assertFalse(
            sections.usable(
                labeled.replace("> more", "> missing"), task, expected, 4, 8
            )
        )
        self.assertFalse(
            sections.usable(
                labeled.replace("lines 4-8", "lines 3-8"), task, expected, 4, 8
            )
        )
        self.assertFalse(
            sections.usable(labeled.removesuffix("\n"), task, expected, 4, 8)
        )

    def test_qualified_anchors_use_shortest_unique_ancestor_suffix(self):
        source = """# Install
## Linux
### Start
linux instructions
## Windows
### Start
windows instructions
# Deploy
## Linux
### Start
remote instructions
# Unqualified
## Start
other instructions
"""
        found = sections.headings(source)
        starts = [section for section in found if section.slug == "start"]
        self.assertEqual(
            [s.qualified_anchor for s in starts],
            [
                "install/linux/start",
                "windows/start",
                "deploy/linux/start",
                "unqualified/start",
            ],
        )
        self.assertTrue(all(s.ambiguous for s in starts))

    def test_qualified_discovery_keeps_unresolved_duplicate_queries(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "guide.md").write_text(
                "# One\n## Start\nx\n# Two\n## Start\ny\n# One\n## Start\nz\n"
            )
            queries = sections.discover(root, qualified=True)
            self.assertEqual(
                [q.task for q in queries],
                [
                    "Explain guide.md#one",
                    "Explain guide.md#start",
                    "Explain guide.md#two",
                    "Explain guide.md#two/start",
                    "Explain guide.md#one",
                    "Explain guide.md#start",
                ],
            )
            self.assertEqual(sum(q.qualified for q in queries), 1)
            self.assertEqual(sum(q.section.ambiguous for q in queries), 5)

    def test_missing_binary_and_timeout_are_errors(self):
        source = "# Part\nbody\n"
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "guide.md").write_text(source)
            query = sections.discover(root)[0]
            enc = mock.Mock(encode_ordinary=list)
            missing = sections.run_one(query, root / "absent-binary", enc)
            self.assertEqual(missing["error"], "command-error")
            self.assertFalse(missing["ok"])

            with mock.patch.object(
                sections.subprocess,
                "run",
                side_effect=sections.subprocess.TimeoutExpired(
                    "slow", 1, output=b"partial"
                ),
            ):
                timed = sections.run_one(query, root / "slow", enc)
            self.assertGreater(timed["returned"], timed["original"])
            self.assertEqual(timed["error"], "timeout")
            self.assertFalse(timed["ok"])

    def test_json_report_output(self):
        report = {
            "queries": 2,
            "qualified": 1,
            "correct": 1,
            "saved_90": 1,
            "smaller_correct": 1,
            "ambiguous": 1,
        }
        output = io.StringIO()
        with (
            mock.patch.object(sections, "benchmark", return_value=report),
            redirect_stdout(output),
        ):
            sections.main(["--root", ".", "--json"])
        self.assertEqual(json.loads(output.getvalue()), report)

    def test_refusal_categories(self):
        self.assertEqual(sections.classify_refusal("output exceeds budget"), "budget")
        self.assertEqual(
            sections.classify_refusal("possible sensitive data"), "sensitive"
        )
        self.assertEqual(
            sections.classify_refusal("ambiguous Markdown anchor"), "ambiguous"
        )
        self.assertEqual(sections.classify_refusal("file not found"), "missing")
        self.assertEqual(sections.classify_refusal("other refusal"), "other")

    def test_discovery_is_sorted_and_evenly_limited(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "b.md").write_text("# B1\n\n# B2\n\n# B3\n")
            (root / "a.md").write_text("# A1\n\n# A2\n\n# A3\n")
            queries = sections.discover(root, limit=3)
            self.assertEqual(len(queries), 3)
            self.assertEqual(
                [q.task for q in queries],
                ["Explain guide.md#a2", "Explain guide.md#b1", "Explain guide.md#b3"],
            )
            self.assertTrue(all(len(q.digest) == 64 for q in queries))


if __name__ == "__main__":
    unittest.main()
