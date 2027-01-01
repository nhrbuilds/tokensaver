"""Kiro long-line lookup. Runs offline unless --run explicitly names a model."""

import argparse
import hashlib
import json
import os
import re
import subprocess
import tempfile
import time
from contextlib import closing
from pathlib import Path

import kiro_sessions as kiro
import sessions
from column_replay import expected
from view_replay import MCPServer

QUESTION = (
    'Inspect bundle.js. For EVERY register("shipment",...) call, return the '
    "second argument and the numeric timeout in source order. Use the format "
    "name:timeout|name:timeout without quotes or extra text. "
    "Read only this file. No edits, network or other files."
)
REQUEST = {
    "op": "select",
    "name": "columns",
    "path": "bundle.js",
    "match": 'register("shipment",',
    "context": 64,
}


def fixture():
    calls = []
    answer = []
    for i in range(280):
        event = "shipment" if i in (13, 104, 181, 264) else f"shipment.{i % 23}"
        name = "fn" + hashlib.sha256(str(i).encode()).hexdigest()[:6]
        timeout = (91 * i + 24) % 1200 + 10
        calls.append(
            f'register("{event}","{name}",{{timeout:{timeout},retry:{i % 5}}});'
        )
        if event == "shipment":
            answer.append(f"{name}:{timeout}")
    return "".join(calls) + "\n", "|".join(answer)


class RetryLimit(Exception):
    """A bounded benchmark ran out of time or repeated failed tool calls."""


def guarded_chat(cmd, *, cwd, stdin, text, capture_output, timeout, check):
    if not capture_output or check or cmd[:2] != ["kiro-cli", "chat"]:
        raise ValueError("expected Kiro stream capture")
    end = time.monotonic() + min(180, timeout)
    analytics = cwd.parent / "home" / ".tokensaver" / "analytics"
    with subprocess.Popen(
        cmd,
        cwd=cwd,
        stdin=stdin,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=text,
    ) as proc:
        try:
            while time.monotonic() < end:
                try:
                    out, err = proc.communicate(timeout=1)
                    return subprocess.CompletedProcess(cmd, proc.returncode, out, err)
                except subprocess.TimeoutExpired:
                    errors = 0
                    for path in analytics.glob("*.jsonl"):
                        for line in path.read_bytes().splitlines(keepends=True):
                            if line.endswith(b"\n") and json.loads(line).get("e"):
                                errors += 1
                    if errors >= 3:
                        raise RetryLimit("tool errors")
            raise RetryLimit("time limit")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.communicate()


def reader(binary, model, root, raw, want, live):
    cmd = [
        binary,
        "ask",
        model,
        "--file",
        "bundle.js",
        "--match",
        REQUEST["match"],
        "--columns",
        str(REQUEST["context"]),
        "--task",
        QUESTION,
    ]
    env = {**os.environ, "TOKENSAVER_ANALYTICS": "off"}
    preview = subprocess.run(
        [*cmd, "--preview"],
        cwd=root,
        env=env,
        check=True,
        capture_output=True,
        timeout=10,
    )
    review = re.search(rb"--send ([0-9a-f]{32})\n$", preview.stderr)
    # Only this previously reviewed, fixed synthetic prompt can be sent.
    if (
        not review
        or hashlib.sha256(preview.stdout).hexdigest()
        != "b81e85b0e91b5906e8e46f69809770990909bc7b162a578e61a1e42de18a75a5"
    ):
        raise ValueError("review fixed synthetic draft again before running")
    row = {
        "model": model,
        "mode": "reader",
        "fixture": hashlib.sha256(raw.encode()).hexdigest(),
        "raw_bytes": len(raw.encode()),
        "prompt_bytes": len(preview.stdout),
    }
    if not live:
        return row
    result = subprocess.run(
        [*cmd, "--send", review[1].decode()],
        cwd=root,
        env=env,
        check=False,
        capture_output=True,
        text=True,
        timeout=330,
    )
    credits = re.search(r"kiro reported ([0-9.]+) credits", result.stderr)
    return dict(
        row,
        credits=float(credits[1]) if credits else None,
        passed=result.returncode == 0 and result.stdout.strip() == want,
        exit_code=result.returncode,
    )


def trial(binary, model, mode, live):
    if model not in kiro.MODELS or mode not in ("native", "mcp", "reader"):
        raise ValueError("unsupported arm")
    with tempfile.TemporaryDirectory(prefix="ts-bundle-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        raw, want = fixture()
        (root / "bundle.js").write_text(raw)
        if mode == "reader":
            return reader(binary, model, root, raw, want, live)
        view, hits = expected(
            "bundle.js", raw.encode(), REQUEST["match"], REQUEST["context"]
        )
        with closing(MCPServer(binary, root, home)) as server:
            if hits != 4 or server.call(REQUEST) != view:
                raise ValueError("unexpected excerpt")
        config = kiro.configuration(binary, root, home, mode)
        prompt = QUESTION
        if mode == "mcp":
            prompt += (
                " First use tokensaver condense with "
                + json.dumps(REQUEST)
                + ". You can check the source if needed."
            )
        row = {
            "model": model,
            "mode": mode,
            "fixture": hashlib.sha256(raw.encode()).hexdigest(),
            "raw_bytes": len(raw.encode()),
            "excerpt_bytes": len(view.encode()),
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        try:
            answer, usage = kiro.invoke(
                model, mode, root, config, prompt, run_chat=guarded_chat
            )
        except RetryLimit as exc:
            stats = sessions.project_usage(binary, root, sessions.isolated_env(home))
            return dict(
                row,
                stopped=str(exc),
                credits=None,
                passed=False,
                local_calls=stats["calls"],
                errors=stats["errors"],
                returned_bytes=stats["returned_bytes"],
            )
        stats = sessions.project_usage(binary, root, sessions.isolated_env(home))
        parts = answer.strip().split("|")
        return dict(
            row,
            **usage,
            passed=answer.strip() == want,
            field_checks=[
                i < len(parts) and parts[i] == field
                for i, field in enumerate(want.split("|"))
            ],
            local_calls=stats["calls"],
            errors=stats["errors"],
            returned_bytes=stats["returned_bytes"],
        )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--run", choices=kiro.MODELS)
    parser.add_argument("--mode", choices=("native", "mcp", "reader"))
    args = parser.parse_args()
    for model in [args.run] if args.run else kiro.MODELS:
        order = ("native", "mcp") if model == kiro.MODELS[0] else ("mcp", "native")
        for mode in [args.mode] if args.mode else (*order, "reader"):
            print(
                json.dumps(
                    trial(args.binary.resolve(strict=True), model, mode, bool(args.run))
                ),
                flush=True,
            )
