"""Validate the frozen regression corpus manifest, fixtures and recorded scores.

No network and no model calls. Run with:
  python3 -B -m unittest discover -s benchmarks -p 'test_regressions.py' -v
"""

import json
import re
import unittest
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BENCH = Path(__file__).resolve().parent
REG = BENCH / "regressions"
MANIFEST = REG / "manifest.json"

EXPECTED_FAILURE_TYPES = [
    "missing-evidence",
    "incorrect-selection",
    "ambiguous-question",
    "model-reasoning",
    "formatting",
    "tool-misuse",
    "recovery-failure",
    "stale-result",
    "budget-exhaustion",
    "client-overhead",
]
EXPECTED_PLAN_CATEGORIES = [
    "smaller-client",
    "preloaded-correctness",
    "focus-correctness",
    "exact-format",
    "grouped-path",
    "runtime-state",
    "exhaustive-listing",
    "configuration-lookup",
    "migration",
    "mcp-recovery",
]
CATEGORIES = (
    "navigation",
    "configuration",
    "runtime",
    "diagnostics",
    "edits",
    "multi-file",
    "formatting",
)
STATUSES = ("fixed", "documented", "evidence-incomplete")
REQUIRED_ENTRY_KEYS = {
    "id",
    "category",
    "plan_category",
    "title",
    "question",
    "expected",
    "exact_format",
    "grader",
    "fixture",
    "historical",
    "failure_type",
    "deterministic",
    "cause",
    "status",
    "check",
    "evidence",
}
REQUIRED_CASE_COUNTS = {
    "smaller-client": 4,
    "preloaded-correctness": 2,
    "focus-correctness": 2,
    "exact-format": 6,
    "grouped-path": 1,
    "runtime-state": 3,
    "exhaustive-listing": 2,
    "configuration-lookup": 4,
    "migration": 1,
    "mcp-recovery": 4,
}
KEBAB = re.compile(r"^[a-z0-9]+(?:-[a-z0-9]+)*$")
CHECK = re.compile(r"^[^:]+::[A-Za-z_][A-Za-z0-9_]*$")
REFERENCE = re.compile(r"^benchmarks/[A-Za-z0-9_./-]+\.py:[A-Za-z_][A-Za-z0-9_]*$")


def load_manifest():
    return json.loads(MANIFEST.read_text(encoding="utf-8"))


def is_arm(value):
    return (
        isinstance(value, dict)
        and set(value) == {"passed", "tokens"}
        and isinstance(value["passed"], bool)
        and (value["tokens"] is None or (type(value["tokens"]) is int and value["tokens"] >= 0))
    )


def row_tokens(row):
    if isinstance(row.get("total"), int):
        return row["total"]
    if "input_including_cache" in row:
        return (
            row["input_including_cache"]
            + row.get("output", 0)
            + row.get("reasoning", 0)
        )
    return None


def resolve_source(source):
    match = re.fullmatch(r"benchmarks/([^ ]+) -> (.+)", source)
    if not match:
        raise AssertionError(f"source must look like 'benchmarks/<file> -> <path>': {source!r}")
    name, pointer = match.groups()
    if not name.endswith(".json"):
        return None
    data = json.loads((BENCH / name).read_text(encoding="utf-8"))
    current = data
    for token in re.findall(r"[A-Za-z_][A-Za-z0-9_]*|\[\d+\]", pointer):
        if token.startswith("["):
            current = current[int(token[1:-1])]
        else:
            current = current[token]
    return current


class RegressionCorpusTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.manifest = load_manifest()
        cls.entries = cls.manifest["entries"]

    def test_failure_type_taxonomy_is_exact(self):
        self.assertEqual(EXPECTED_FAILURE_TYPES, self.manifest["failure_types"])

    def test_plan_category_taxonomy_is_exact(self):
        observed = {entry["plan_category"] for entry in self.entries}
        self.assertEqual(set(EXPECTED_PLAN_CATEGORIES), observed)

    def test_manifest_top_level(self):
        self.assertEqual(1, self.manifest["version"])
        self.assertIsInstance(self.manifest["note"], str)
        self.assertTrue(self.manifest["note"].strip())
        self.assertIsInstance(self.entries, list)
        self.assertGreater(len(self.entries), 0)
        self.assertEqual({"version", "note", "failure_types", "entries"}, set(self.manifest))

    def test_entry_schema_types_and_unique_ids(self):
        seen = set()
        for entry in self.entries:
            with self.subTest(entry=entry.get("id")):
                self.assertTrue(REQUIRED_ENTRY_KEYS.issubset(entry))
                self.assertTrue(set(entry) <= REQUIRED_ENTRY_KEYS | {"versioned"})
                identifier = entry["id"]
                self.assertIsInstance(identifier, str)
                self.assertTrue(KEBAB.fullmatch(identifier), identifier)
                self.assertNotIn(identifier, seen)
                seen.add(identifier)
                self.assertIn(entry["category"], CATEGORIES)
                self.assertIn(entry["plan_category"], EXPECTED_PLAN_CATEGORIES)
                self.assertIn(entry["failure_type"], self.manifest["failure_types"])
                self.assertIn(entry["status"], STATUSES)
                for field in ("title", "question", "expected", "cause"):
                    self.assertIsInstance(entry[field], str)
                    self.assertTrue(entry[field].strip(), field)
                self.assertTrue(entry["exact_format"] is None or (isinstance(entry["exact_format"], str) and entry["exact_format"].strip()))
                self.assertIsInstance(entry["deterministic"], bool)
                self.assertTrue(entry["check"] is None or (isinstance(entry["check"], str) and CHECK.fullmatch(entry["check"])))
                grader = entry["grader"]
                self.assertIsInstance(grader, dict)
                self.assertEqual({"reference", "rule"}, set(grader))
                self.assertIsInstance(grader["rule"], str)
                self.assertTrue(grader["rule"].strip())
                self.assertRegex(grader["reference"], REFERENCE)
                fixture = entry["fixture"]
                self.assertIsInstance(fixture, dict)
                self.assertEqual({"dir", "files", "generator"}, set(fixture))
                self.assertEqual(f"{entry['category']}/{identifier}", fixture["dir"])
                self.assertRegex(fixture["generator"], REFERENCE)
                self.assertIsInstance(fixture["files"], list)
                self.assertTrue(fixture["files"])
                self.assertEqual(len(fixture["files"]), len(set(fixture["files"])))
                for name in fixture["files"]:
                    self.assertIsInstance(name, str)
                    self.assertTrue(name)
                    self.assertNotIn("..", Path(name).parts)
                    self.assertFalse(Path(name).is_absolute())
                historical = entry["historical"]
                self.assertIsInstance(historical, dict)
                self.assertEqual({"source", "native", "prepared", "model", "note"}, set(historical))
                self.assertIsInstance(historical["source"], str)
                self.assertTrue(historical["source"].startswith("benchmarks/"))
                self.assertTrue(is_arm(historical["native"]))
                self.assertTrue(is_arm(historical["prepared"]))
                for field in ("model", "note"):
                    self.assertIsInstance(historical[field], str)
                    self.assertTrue(historical[field].strip())
                evidence = entry["evidence"]
                self.assertIsInstance(evidence, dict)
                self.assertEqual({"answer_saved", "note"}, set(evidence))
                self.assertIsInstance(evidence["answer_saved"], bool)
                self.assertIsInstance(evidence["note"], str)
                self.assertTrue(evidence["note"].strip())

    def test_category_directories_match_manifest(self):
        claimed = {category: set() for category in CATEGORIES}
        for entry in self.entries:
            claimed[entry["category"]].add(entry["id"])
        top_dirs = {path.name for path in REG.iterdir() if path.is_dir()}
        self.assertTrue(top_dirs <= set(CATEGORIES), top_dirs)
        self.assertGreaterEqual(len(top_dirs), 4)
        for category in top_dirs:
            self.assertTrue(claimed.get(category), category)
            actual = {path.name for path in (REG / category).iterdir() if path.is_dir()}
            self.assertEqual(claimed[category], actual, category)
        for entry in self.entries:
            directory = REG / entry["category"] / entry["id"]
            self.assertTrue(directory.is_dir(), directory)

    def test_fixture_files_exist_and_are_utf8(self):
        for entry in self.entries:
            with self.subTest(entry=entry["id"]):
                directory = REG / entry["fixture"]["dir"]
                listed = set(entry["fixture"]["files"])
                actual = {
                    path.relative_to(directory).as_posix()
                    for path in directory.rglob("*")
                    if path.is_file()
                }
                self.assertEqual(listed, actual)
                for relative in sorted(actual):
                    path = directory / relative
                    data = path.read_bytes()
                    self.assertTrue(data, f"empty fixture file: {path}")
                    text = data.decode("utf-8")
                    self.assertTrue(text.strip(), f"blank fixture file: {path}")
                self.assertIn("question.txt", actual)
                self.assertIn("expected.txt", actual)
                question = (directory / "question.txt").read_text(encoding="utf-8").strip()
                expected = (directory / "expected.txt").read_text(encoding="utf-8").strip()
                self.assertEqual(entry["question"].strip(), question)
                self.assertEqual(entry["expected"].strip(), expected)
                if entry["exact_format"] is None:
                    self.assertNotIn("format.txt", actual)
                else:
                    self.assertIn("format.txt", actual)
                    fmt = (directory / "format.txt").read_text(encoding="utf-8").strip()
                    self.assertEqual(entry["exact_format"].strip(), fmt)

    def test_go_fixtures_stay_out_of_the_go_package_tree(self):
        # A .go file anywhere under the module is treated as a package by
        # "go build ./...". Go fixtures must sit under a testdata directory,
        # which the go tool ignores.
        for entry in self.entries:
            for relative in entry["fixture"]["files"]:
                if relative.endswith(".go"):
                    self.assertTrue(
                        relative.startswith("testdata/"),
                        f"{entry['id']}: {relative} would join the go package tree",
                    )

    def test_all_plan_categories_and_required_cases_present(self):
        counts = Counter(entry["plan_category"] for entry in self.entries)
        for category, minimum in REQUIRED_CASE_COUNTS.items():
            self.assertGreaterEqual(counts[category], minimum, category)

    def test_checks_resolve_to_existing_go_tests(self):
        checked = 0
        for entry in self.entries:
            if entry["check"] is None:
                continue
            checked += 1
            path_part, test_name = entry["check"].split("::", 1)
            path = ROOT / path_part
            self.assertTrue(path.is_file(), path_part)
            text = path.read_text(encoding="utf-8")
            self.assertIn(f"func {test_name}(", text, entry["id"])
        self.assertGreaterEqual(checked, 2)

    def test_status_honesty(self):
        for entry in self.entries:
            with self.subTest(entry=entry["id"]):
                self.assertTrue(entry["cause"].strip())
                if entry["status"] == "fixed":
                    self.assertIsNotNone(entry["check"], "fixed entry needs a named check")
                else:
                    self.assertIsNone(entry["check"], "only fixed entries may name a check")
                if entry["status"] == "evidence-incomplete":
                    self.assertFalse(entry["evidence"]["answer_saved"])
                if entry["status"] == "documented":
                    self.assertTrue(entry["evidence"]["answer_saved"])

    def test_deterministic_true_requires_check_or_software_gap(self):
        for entry in self.entries:
            if entry["deterministic"]:
                self.assertTrue(
                    entry["check"] is not None or "software_gap" in entry["evidence"]["note"],
                    entry["id"],
                )

    def test_versioned_entries_preserve_original(self):
        versioned_entries = [entry for entry in self.entries if "versioned" in entry]
        self.assertGreaterEqual(len(versioned_entries), 3)
        for entry in self.entries:
            with self.subTest(entry=entry["id"]):
                ambiguous = entry["failure_type"] == "ambiguous-question"
                self.assertEqual(ambiguous, "versioned" in entry)
                if not ambiguous:
                    continue
                versioned = entry["versioned"]
                self.assertEqual({"original", "corrected"}, set(versioned))
                original = versioned["original"]
                corrected = versioned["corrected"]
                self.assertEqual({"wording", "expected", "grader"}, set(original))
                self.assertEqual(entry["question"], original["wording"])
                self.assertEqual(entry["expected"], original["expected"])
                self.assertEqual(entry["grader"], original["grader"])
                self.assertIn("version", corrected)
                self.assertEqual(2, corrected["version"])
                self.assertIsInstance(corrected["wording"], str)
                self.assertTrue(corrected["wording"].strip())
                self.assertNotEqual(entry["question"], corrected["wording"])
                self.assertIsInstance(corrected["expected"], str)
                self.assertTrue(corrected["expected"].strip())
                directory = REG / entry["fixture"]["dir"]
                v2_question = (directory / "question-v2.txt").read_text(encoding="utf-8").strip()
                v2_expected = (directory / "expected-v2.txt").read_text(encoding="utf-8").strip()
                self.assertEqual(corrected["wording"].strip(), v2_question)
                self.assertEqual(corrected["expected"].strip(), v2_expected)

    def test_grader_and_generator_references_resolve(self):
        for entry in self.entries:
            for kind, reference in (
                ("grader", entry["grader"]["reference"]),
                ("generator", entry["fixture"]["generator"]),
            ):
                with self.subTest(entry=entry["id"], kind=kind):
                    path_part, anchor = reference.rsplit(":", 1)
                    path = ROOT / path_part
                    self.assertTrue(path.is_file(), reference)
                    text = path.read_text(encoding="utf-8")
                    self.assertRegex(
                        text,
                        rf"(?m)^def {re.escape(anchor)}\(",
                        reference,
                    )

    def test_historical_scores_match_json_recordings(self):
        checked = 0
        for entry in self.entries:
            source = entry["historical"]["source"]
            row = resolve_source(source)
            if row is None:
                continue
            checked += 1
            with self.subTest(entry=entry["id"], source=source):
                self.assertIsInstance(row, dict)
                self.assertIsInstance(row.get("passed"), bool)
                expected_tokens = row_tokens(row)
                arms = [entry["historical"]["native"], entry["historical"]["prepared"]]
                matched = [
                    arm
                    for arm in arms
                    if arm["passed"] == row["passed"] and arm["tokens"] == expected_tokens
                ]
                self.assertTrue(
                    matched,
                    f"{entry['id']}: source row passed={row['passed']} tokens={expected_tokens} "
                    f"does not match either arm {arms}",
                )
        self.assertGreater(checked, 10)

    def test_readme_present(self):
        readme = REG / "README.md"
        self.assertTrue(readme.is_file())
        text = readme.read_text(encoding="utf-8")
        self.assertTrue(text.strip())
        for word in ("manifest.json", "failure", "version", "unittest"):
            self.assertIn(word, text.lower())


if __name__ == "__main__":
    unittest.main()
