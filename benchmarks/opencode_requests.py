"""Measure OpenCode's serialized first request against a loopback responder.

Only generated fixtures are used. This does not test model answers. OpenCode
may consult its model catalog on startup. No upstream inference is needed.
"""

import argparse
import hashlib
import json
import statistics
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import sessions
import tiktoken

MODES = ("default", "deny", "reader")
ENCODING = "o200k_base"


def validate_request(data, prompt, mode):
    if data.get("model") != "sample":
        raise ValueError("unexpected model")
    messages = data["messages"]
    if [m["role"] for m in messages] != ["system", "user"] or messages[1][
        "content"
    ].strip() != prompt.strip():
        raise ValueError("changed prompt or unexpected context")
    tools = len(data.get("tools", []))
    if (mode == "default") != (tools > 0):
        raise ValueError("unexpected tool list")
    return tools


def request(binary, prompt, mode, enc):
    with tempfile.TemporaryDirectory(prefix="ts-oc-request-") as tmp:
        home = Path(tmp)
        root = home / "project"
        root.mkdir()
        env = sessions.isolated_env(home)
        env["TMPDIR"] = tmp
        args = [
            "opencode",
            "run",
            "--standalone",
            "--archived",
            "--format",
            "json",
            "--title",
            "TokenSaver question",
            "-m",
            "trial/sample",
        ]
        cfg = {}
        if mode == "reader":
            cfg = json.loads(
                subprocess.check_output(
                    [binary, "config", "opencode", "--reader"],
                    cwd=root,
                    env=env,
                    timeout=10,
                )
            )
            args.extend(["--agent", "tokensaver-reader"])
        elif mode == "deny":
            cfg["permissions"] = [{"action": "*", "resource": "*", "effect": "deny"}]
        requests = []

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_POST(self):
                n = int(self.headers.get("Content-Length", 0))
                if self.path != "/v1/chat/completions" or not 0 < n < 1 << 20:
                    self.send_error(400)
                    return
                requests.append(json.loads(self.rfile.read(n)))
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                for delta, reason in [
                    ({"role": "assistant", "content": "ready"}, None),
                    ({}, "stop"),
                ]:
                    chunk = {
                        "id": "chatcmpl-local",
                        "created": 1800000000,
                        "object": "chat.completion.chunk",
                        "model": "sample",
                        "choices": [
                            {"index": 0, "delta": delta, "finish_reason": reason}
                        ],
                    }
                    self.wfile.write(("data: " + json.dumps(chunk) + "\n\n").encode())
                self.wfile.write(b"data: [DONE]\n\n")

        with HTTPServer(("127.0.0.1", 0), Handler) as server:
            cfg["providers"] = {
                "trial": {
                    "settings": {
                        "apiKey": "local-only",
                        "baseURL": f"http://127.0.0.1:{server.server_port}/v1",
                    },
                    "models": {"sample": {"modelID": "sample"}},
                    "package": "@opencode/ai/providers/openai-compatible",
                }
            }
            (root / "opencode.json").write_text(json.dumps(cfg))
            loop = threading.Thread(
                target=server.serve_forever, args=(0.05,), daemon=True
            )
            loop.start()
            try:
                result = subprocess.run(
                    args,
                    cwd=root,
                    env=env,
                    text=True,
                    input=prompt,
                    capture_output=True,
                    timeout=60,
                    check=True,
                )
            finally:
                server.shutdown()
                loop.join()
        events = [json.loads(line) for line in result.stdout.splitlines()]
        if (
            len(requests) != 1
            or [e["type"] for e in events] != ["step_start", "text", "step_finish"]
            or events[1]["part"]["text"] != "ready"
            or events[2]["part"]["reason"] != "stop"
        ):
            raise ValueError("expected one clean local completion")
        data = requests[0]
        tools = validate_request(data, prompt, mode)
        serialized = json.dumps(data, ensure_ascii=False, separators=(",", ":"))
        return {"tools": tools, "request_tokens": len(enc.encode_ordinary(serialized))}


def summary(rows):
    if sorted(r["task"] for r in rows) != list(sessions.TASKS):
        raise ValueError("missing or duplicate task")
    result = {}
    for mode in MODES:
        values = []
        for row in rows:
            item = row[mode]
            if (
                row["family"] != sessions.FAMILIES[row["task"]]
                or item["request_tokens"] <= 0
                or (item["tools"] > 0) != (mode == "default")
            ):
                raise ValueError("inconsistent trial")
            values.append(item["request_tokens"])
        result[mode] = sum(values)
    for mode in ("default", "deny"):
        ratios = [
            r["reader"]["request_tokens"] / r[mode]["request_tokens"] for r in rows
        ]
        result["vs_" + mode] = {
            "reduction": round(100 * (1 - result["reader"] / result[mode]), 2),
            "median": round(100 * (1 - statistics.median(ratios)), 2),
            "saved_90": sum(r <= 0.1 for r in ratios),
            "smaller": sum(r < 1 for r in ratios),
        }
    return result


def trial(binary, i, enc):
    with tempfile.TemporaryDirectory(prefix="ts-oc-task-") as tmp:
        home = Path(tmp)
        root = home / "project"
        root.mkdir()
        task, _, _ = sessions.task(root, i)
        prompt = subprocess.check_output(
            [binary, "ask", "opencode", "--preview", "--task", task],
            cwd=root,
            env=sessions.isolated_env(home),
            stderr=subprocess.PIPE,
            text=True,
            timeout=10,
        )
    if not prompt.endswith(task + "\n"):
        raise ValueError("task missing from prepared evidence")
    row = {
        "task": i,
        "family": sessions.FAMILIES[i],
        "prompt_tokens": len(enc.encode_ordinary(prompt)),
        "prompt_digest": hashlib.sha256(prompt.encode()).hexdigest(),
    }
    for mode in MODES:
        row[mode] = request(binary, prompt, mode, enc)
    return row


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    opts = parser.parse_args()
    encoding = tiktoken.get_encoding(ENCODING)
    rows = [
        trial(opts.binary.resolve(strict=True), i, encoding) for i in sessions.TASKS
    ]
    print(
        json.dumps(
            {"encoding": ENCODING, "totals": summary(rows), "rows": rows}, indent=2
        )
    )
