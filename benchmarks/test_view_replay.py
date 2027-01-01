"""Offline tests for MCP view protocol reconstruction and token accounting."""

import base64
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace

import view_replay


class ViewReplayTests(unittest.TestCase):
    def test_raw_body_is_exact(self):
        body = "alpha\nbeta\n"
        self.assertEqual(view_replay.validate_raw(body, body), body)
        with self.assertRaises(ValueError):
            view_replay.validate_raw(body.rstrip(), body)

    def test_first_unchanged_and_changed_view_reconstruction(self):
        original = "line 1\nline 2\n"
        header = "view:" + base64.urlsafe_b64encode(b"a" * 32).decode().rstrip("=")
        returned, body = view_replay.reconstruct_view(
            header + "\n" + original, None, None
        )
        self.assertEqual((returned, body), (header, original))
        self.assertEqual(
            view_replay.reconstruct_view("view unchanged\n", header, original),
            (header, original),
        )
        updated = "line 1\nchanged\n"
        next_header = "view:" + base64.urlsafe_b64encode(b"b" * 32).decode().rstrip("=")
        self.assertEqual(
            view_replay.reconstruct_view(
                next_header + "\n" + updated, header, original
            ),
            (next_header, updated),
        )
        with self.assertRaises(ValueError):
            view_replay.reconstruct_view("view unchanged\n", None, None)
        reconstructed_header, reconstructed_body = view_replay.reconstruct_view(
            next_header + "\nwrong\n", header, original
        )
        self.assertEqual(reconstructed_header, next_header)
        self.assertNotEqual(reconstructed_body, updated)

    def test_since_field_is_counted_with_arguments(self):
        enc = SimpleNamespace(encode_ordinary=str.encode)
        base = view_replay.read_args("x.py")
        changed = view_replay.read_args("x.py", "view:abc")
        base_count = view_replay.token_counts(base, "body\n", enc)
        changed_count = view_replay.token_counts(changed, "view unchanged\n", enc)
        self.assertGreater(changed_count["args_tokens"], base_count["args_tokens"])
        self.assertEqual(
            changed_count["response_tokens"],
            len(enc.encode_ordinary("view unchanged\n")),
        )

    def test_numbered_source_oracle_and_single_line_change(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "module.py"
            original = "".join(f"line {i}\n" for i in range(1, 122))
            path.write_text(original)
            expected = "".join(f"{i}: line {i}\n" for i in range(1, 121))
            self.assertEqual(view_replay.source_range_body(path), expected)
            changed = view_replay.changed_body(path)
            self.assertEqual(
                sum(
                    a != b for a, b in zip(original.splitlines(), changed.splitlines())
                ),
                1,
            )
            path.write_text(changed)
            self.assertNotEqual(view_replay.source_range_body(path), expected)

    def test_scenario_totals_count_responses_separately(self):
        result = view_replay.scenario_totals(
            [{"args_tokens": 10, "response_tokens": 100}],
            [{"args_tokens": 12, "response_tokens": 4}],
        )
        self.assertEqual(result["raw_args_plus_responses"], 110)
        self.assertEqual(result["view_args_plus_responses"], 16)
        self.assertEqual(result["raw_response_tokens"], 100)
        self.assertEqual(result["view_response_tokens"], 4)
        self.assertEqual(result["savings_percent"], 85.45)


if __name__ == "__main__":
    unittest.main()
