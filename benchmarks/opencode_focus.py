"""Compare OpenCode MCP exchanges with fixed, local tool requests.

The loopback provider scripts one brief call or a targeted read after preload.
OpenCode may refresh its model catalog. No model performs inference here.
"""

import argparse
import hashlib
import json
import statistics
import subprocess
import tempfile
import threading
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import sessions
import tiktoken

MODES = ("standard", "direct", "focus", "preload")
ENCODING = "o200k_base"
PROBE = "verification-marker-4281"


def compact(data):
    return json.dumps(data, ensure_ascii=False, separators=(",", ":"))


def evidence(sent, question):
    """Return the evidence before the exact task suffix of a sent draft.

    Only the suffix the CLI appends is removed, so whitespace in the evidence,
    including a final newline, and any earlier Task line are kept.
    """
    if not isinstance(question, str) or not question:
        raise ValueError("missing question")
    suffix = "\nTask\n" + question
    if not sent.endswith(suffix):
        raise ValueError("missing task suffix")
    text = sent[: -len(suffix)]
    if not text.startswith("Project evidence"):
        raise ValueError("missing project evidence")
    return text


def preload(binary, root, env, question):
    """Return the reviewed draft without the one newline the CLI ends it with."""
    draft = subprocess.check_output(
        [binary, "brief", "--auto", "--agent", "opencode", "--task", question],
        cwd=root,
        env={**env, "TOKENSAVER_ANALYTICS": "off"},
        text=True,
        timeout=15,
    )
    if not draft.endswith("\n"):
        raise ValueError("missing final newline")
    draft = draft[:-1]
    evidence(draft, question)
    return draft


def invocation(mode, prompt):
    if mode == "preload":
        return "tokensaver_condense", {"op": "read", "path": "verification.txt"}
    args = {"op": "brief", "task": prompt}
    if mode == "standard":
        return "execute", {
            "code": "return await tools.tokensaver.condense(" + compact(args) + ")"
        }
    return "tokensaver_condense", args


def config(binary, root, env, mode):
    def load(focus):
        return json.loads(
            subprocess.check_output(
                [
                    binary,
                    "config",
                    "opencode",
                    "--stdio",
                    *(["--focus"] if focus else []),
                    "--root",
                    root,
                ],
                cwd=root,
                env=env,
                timeout=10,
            )
        )

    cfg = load(mode in ("focus", "preload"))
    if mode == "direct":
        cfg["agents"] = load(True)["agents"]
    return cfg


def contents(requests, mode, prompt, question=None):
    if len(requests) != 2:
        raise ValueError("expected two requests")
    first, last = requests
    name, _ = invocation(mode, prompt)
    tools = [t["function"]["name"] for t in first["tools"]]
    if (
        name not in tools
        or (mode != "standard" and tools != [name])
        or first["tools"] != last["tools"]
    ):
        raise ValueError("unexpected tool exposure")
    messages = last["messages"]
    if (
        first["model"] != "sample"
        or last["model"] != "sample"
        or first["messages"] != messages[:2]
        or [m["role"] for m in messages] != ["system", "user", "assistant", "tool"]
        or messages[1]["content"] != prompt
        or messages[-1]["tool_call_id"] != "call_brief"
    ):
        raise ValueError("unexpected request sequence")
    text = messages[-1]["content"]
    if mode == "preload":
        if (
            PROBE in prompt
            or not isinstance(text, str)
            or PROBE not in text.splitlines()
        ):
            raise ValueError("failed to retrieve separate evidence")
        return evidence(prompt, question), len(tools)
    if not isinstance(text, str) or not text.startswith("Project evidence"):
        raise ValueError("missing project evidence")
    return text, len(tools)


def exchange(binary, mode, i, enc):
    with tempfile.TemporaryDirectory(prefix="ts-focus-") as tmp:
        home, root = Path(tmp) / "home", Path(tmp) / "project"
        home.mkdir()
        root.mkdir()
        env = sessions.isolated_env(home)
        env["TMPDIR"] = tmp
        question, _, _ = sessions.task(root, i)
        prompt = question
        if mode == "preload":
            (root / "verification.txt").write_text(PROBE + "\n")
            prompt = preload(binary, root, env, question)
        tool, arguments = invocation(mode, prompt)
        cfg = config(binary, root, env, mode)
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
                if len(requests) == 1:
                    call = {
                        "index": 0,
                        "id": "call_brief",
                        "type": "function",
                        "function": {"name": tool, "arguments": compact(arguments)},
                    }
                    reply, stop = (
                        {"role": "assistant", "tool_calls": [call]},
                        "tool_calls",
                    )
                else:
                    reply, stop = {"role": "assistant", "content": "ready"}, "stop"
                for delta, reason in [(reply, None), ({}, stop)]:
                    chunk = {
                        "id": "chatcmpl-local",
                        "object": "chat.completion.chunk",
                        "created": 1800000000,
                        "model": "sample",
                        "choices": [
                            {"index": 0, "delta": delta, "finish_reason": reason}
                        ],
                    }
                    self.wfile.write(("data: " + compact(chunk) + "\n\n").encode())
                self.wfile.write(b"data: [DONE]\n\n")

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
        if mode != "standard":
            args += ["--agent", "tokensaver-focus"]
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
                    timeout=70,
                    check=True,
                )
            finally:
                server.shutdown()
                loop.join()
        events = [json.loads(line) for line in result.stdout.splitlines()]
        if (
            [e["type"] for e in events]
            != [
                "step_start",
                "tool_use",
                "step_finish",
                "step_start",
                "text",
                "step_finish",
            ]
            or events[1]["part"]["tool"] != tool
            or events[1]["part"]["state"]["status"] != "completed"
            or events[-2]["part"]["text"] != "ready"
            or events[-1]["part"]["reason"] != "stop"
        ):
            raise ValueError(f"unexpected {mode} completion for {i}")
        usage = sessions.project_usage(binary, root, env)
        if usage["calls"] != 1 or usage["errors"]:
            raise ValueError("missing successful TokenSaver call")
        text, tools = contents(requests, mode, prompt, question)
        counts = [len(enc.encode_ordinary(compact(body))) for body in requests]
        return text, {"tools": tools, "first": counts[0], "second": counts[1]}


def trial(binary, i, enc):
    row = {"task": i, "family": sessions.FAMILIES[i]}
    expected = None
    for mode in MODES:
        text, row[mode] = exchange(binary, mode, i, enc)
        if expected is None:
            expected = text
            row["evidence_digest"] = hashlib.sha256(text.encode()).hexdigest()
        elif text != expected:
            raise ValueError(f"changed evidence for {i}")
    return row


def summary(rows):
    if sorted(r["task"] for r in rows) != list(sessions.TASKS):
        raise ValueError("incomplete trial")
    results = {}
    totals = {}
    modes = MODES if any("preload" in r for r in rows) else MODES[:-1]
    for mode in modes:
        for row in rows:
            if mode not in row:
                raise ValueError("incomplete mode")
            item = row[mode]
            if (
                row["family"] != sessions.FAMILIES[row["task"]]
                or not row["evidence_digest"]
                or min(item["first"], item["second"], item["tools"]) <= 0
                or mode != "standard"
                and item["tools"] != 1
            ):
                raise ValueError("inconsistent trial")
        totals[mode] = [r[mode]["first"] + r[mode]["second"] for r in rows]
        results[mode] = sum(totals[mode])

    def compare(values, base):
        ratios = [a / b for a, b in zip(values, totals[base], strict=True)]
        return {
            "reduction": round(100 * (1 - sum(values) / results[base]), 2),
            "median": round(100 * (1 - statistics.median(ratios)), 2),
            "saved_90": sum(r <= 0.1 for r in ratios),
            "smaller": sum(r < 1 for r in ratios),
        }

    for mode in ("standard", "direct"):
        results["vs_" + mode] = compare(totals["focus"], mode)
    if "preload" in totals:
        first = [r["preload"]["first"] for r in rows]
        results["preload_first_only"] = sum(first)
        for base in ("standard", "focus"):
            results["first_only_vs_" + base] = compare(first, base)
            results["with_read_vs_" + base] = compare(totals["preload"], base)
    return results


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    opts = parser.parse_args()
    binary = opts.binary.resolve(strict=True)
    enc = tiktoken.get_encoding(ENCODING)
    with ThreadPoolExecutor(max_workers=2) as pool:
        rows = list(pool.map(lambda i: trial(binary, i, enc), sessions.TASKS))
    print(
        json.dumps(
            {"encoding": ENCODING, "totals": summary(rows), "rows": rows}, indent=2
        )
    )
