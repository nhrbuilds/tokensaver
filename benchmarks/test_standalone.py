"""Exercise the helper with fake executables only. No provider access."""

import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import standalone as study


class StandaloneTest(unittest.TestCase):
    def run_script(self, args, body, status=0):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for name in ("claude", "codex"):
                client = root / name
                client.write_text("""#!/usr/bin/env python3
import json,os,sys
from pathlib import Path
args=sys.argv[1:]
row={"args":args,"stdin":sys.stdin.read()}
if "--output-schema" in args:
    schema=Path(args[args.index("--output-schema")+1])
    row.update(schema=str(schema),schema_body=json.loads(schema.read_text()),schema_mode=schema.stat().st_mode & 0o777)
for arg in args:
    if arg.startswith("model_instructions_file="):
        path=Path(json.loads(arg.split("=",1)[1]))
        row.update(file=str(path),rules=path.read_text(),mode=path.stat().st_mode & 0o777)
print(json.dumps(row))
sys.exit(int(os.environ["FAKE_STATUS"]))
""")
                client.chmod(0o755)
            return subprocess.run(
                ["sh", str(study.SCRIPT), *args],
                cwd=root,
                env={
                    "PATH": str(root) + os.pathsep + os.environ["PATH"],
                    "HOME": tmp,
                    "FAKE_STATUS": str(status),
                },
                input=body,
                text=True,
                capture_output=True,
                timeout=5,
                check=False,
            )

    def test_reject_invalid_requests_without_client(self):
        for args, body in [
            (["codex", "read"], ""),
            (["claude", "patch"], "   \n"),
            (["other", "read"], "hello"),
            (["claude", "edit"], "hello"),
            (["codex", "read", "--help"], "hello"),
            (["codex", "read", "low", "-c"], "hello"),
        ]:
            result = self.run_script(args, body)
            self.assertEqual(result.returncode, 2)
            self.assertFalse(result.stdout)

    def test_schema_is_bound_to_snapshot(self):
        token = bytes(range(10)).hex()
        header = "TokenSaver snapshot " + token + " EENN"
        body = header + "\nEvidence\nTokenSaver snapshot " + "0" * 20 + "\n"
        for status in (0, 9):
            result = self.run_script(
                ["codex", "structured", "low", "--events"], body, status
            )
            self.assertEqual(result.returncode, status, result.stderr)
            data = json.loads(result.stdout)
            self.assertEqual(data["stdin"], body)
            self.assertIn("--json", data["args"])
            self.assertIn("read-only", data["args"])
            self.assertEqual(data["schema_mode"], 0o600)
            self.assertFalse(Path(data["file"]).exists())
            self.assertFalse(Path(data["schema"]).exists())
            schema = data["schema_body"]
            self.assertEqual(schema["properties"]["base"]["enum"], [token])
            old, new = schema["properties"]["edits"]["items"]["anyOf"]
            self.assertEqual(old["required"], ["target", "old", "new"])
            self.assertEqual(old["properties"]["target"]["enum"], [1, 2])
            self.assertEqual(new["properties"]["target"]["enum"], [3, 4])
            self.assertEqual(old["properties"]["old"]["minItems"], 1)
            self.assertEqual(new["properties"]["old"]["maxItems"], 0)
            self.assertEqual(new["properties"]["new"]["minItems"], 1)
        for invalid in [
            token,
            header + "a",
            header[:-1] + ";",
            header[:-4],
            header + "E",
            header + "N" * 16,
            header.upper(),
        ]:
            self.assertEqual(
                self.run_script(["codex", "structured"], invalid + "\nTask").returncode,
                2,
            )
        self.assertEqual(self.run_script(["claude", "structured"], body).returncode, 2)

    def test_structured_line_roles(self):
        header = "TokenSaver snapshot 0123456789abcdeffedc "
        for roles, keys in (
            ("LL", ["target", "line", "relative"]),
            ("RR", ["target", "first", "last", "new"]),
        ):
            with self.subTest(roles=roles):
                result = self.run_script(["codex", "structured"], header + roles + "\n")
                self.assertEqual(result.returncode, 0, result.stderr)
                schema = json.loads(result.stdout)["schema_body"]
                (item,) = schema["properties"]["edits"]["items"]["anyOf"]
                self.assertEqual(item["required"], keys)
                self.assertEqual(item["properties"]["target"]["enum"], [1, 2])
                self.assertFalse(item["additionalProperties"])
                for key in keys[1:-1]:
                    self.assertEqual(
                        item["properties"][key], {"type": "integer", "minimum": 1}
                    )
        for mixed in ("EL", "RN", "LR", "RE", "NL", "L" * 17):
            result = self.run_script(["codex", "structured"], header + mixed + "\n")
            self.assertEqual(result.returncode, 2)
            self.assertFalse(result.stdout)

    def test_pair_is_opt_in(self):
        for client in ("codex", "claude"):
            for mode in ("read", "pair"):
                result = self.run_script([client, mode], "prompt")
                self.assertEqual(result.returncode, 0, result.stderr)
                row = json.loads(result.stdout)
                rules = (
                    row.get("rules")
                    or row["args"][row["args"].index("--system-prompt") + 1]
                )
                self.assertEqual(
                    "one matched input and output pair" in rules, mode == "pair"
                )
                self.assertEqual(row["stdin"], "prompt\n")

    def test_scoped_flags_and_cleanup(self):
        body = "  -c words \\ ç\nsecond line\n\n"
        for agent in ("codex", "claude"):
            for events in (False, True):
                args = [agent, "patch" if events else "read", "medium"]
                if events:
                    args.append("--events")
                result = self.run_script(args, body, 9 if events else 0)
                self.assertEqual(result.returncode, 9 if events else 0, result.stderr)
                data = json.loads(result.stdout)
                self.assertEqual(data["stdin"], body)
                cmd = data["args"]
                self.assertNotIn("second line", str(cmd))
                if agent == "codex":
                    self.assertIn("--ephemeral", cmd)
                    self.assertIn("shell_tool", cmd)
                    self.assertIn("read-only", cmd)
                    self.assertEqual("--json" in cmd, events)
                    self.assertEqual(data["mode"], 0o600)
                    self.assertFalse(Path(data["file"]).exists())
                    rules = data["rules"]
                else:
                    self.assertIn("--strict-mcp-config", cmd)
                    self.assertIn("--no-session-persistence", cmd)
                    self.assertEqual(cmd[cmd.index("--tools") + 1], "")
                    self.assertEqual("stream-json" in cmd, events)
                    rules = cmd[cmd.index("--system-prompt") + 1]
                self.assertIn("JSON array" if events else "UNRESOLVED", rules)

    @patch("standalone.call")
    def test_mismatched_control_stops_before_usage(self, call):
        control = study.previous()["workflows/0"][0]

        def job(*, client_call):
            with tempfile.TemporaryDirectory() as tmp:
                client_call("codex", Path(tmp), tmp, None, "\nTask\n", False, pipe=True)

        with self.assertRaises(ValueError):
            study.trial("workflows/0", job, control, True)
        call.assert_not_called()

    def test_missing_or_altered_data_fails(self):
        for field, value in [
            ("fixture", "wrong"),
            ("enabled", False),
            ("total", 0),
            ("cache_read", -1),
            ("mode", "edit"),
            ("profile_effort", "other"),
            ("prepared", False),
        ]:
            data = study.recorded()
            data["revised"][0][field] = value
            with self.assertRaises(ValueError):
                study.report(data)
        data = study.recorded()
        data["initial"].pop()
        with self.assertRaises(ValueError):
            study.report(data)

    def test_recorded_totals(self):
        data = study.recorded()
        result = study.report(data)
        self.assertEqual(result["initial"]["all"]["passed"], [40, 37])
        overall = result["revised"]["all"]
        self.assertEqual(overall["tokens"], [1913764, 175026])
        self.assertEqual(overall["excluding_cache_reads"], [323302, 141234])
        self.assertEqual(overall["if_all_failures_retried_tokens"], 278076)
        self.assertEqual(overall["cheaper_and_passed"], 45)
        self.assertEqual(overall["saved_90_and_passed"], 31)
        self.assertEqual(overall["lost_vs_previous"], [])
        self.assertEqual(overall["lost_vs_native"], [])
        rows = study.native_recorded()
        self.assertEqual(len({r["family"] for r in rows}), 10)
        ctrl = study.comparison(rows, data["revised"])
        self.assertEqual(ctrl["lean_native"]["tokens"], [168206, 32848])
        self.assertEqual(ctrl["earlier_native"]["tokens"], [424408, 32848])
        self.assertEqual(ctrl["lean_native"]["passed"], [10, 10])
        rows[0]["fixture"] = "wrong"
        with self.assertRaises(ValueError):
            study.comparison(rows, data["revised"])
