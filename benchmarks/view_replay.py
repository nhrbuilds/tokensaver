"""Replay MCP read snapshots and measure repeated unchanged-view overhead."""

import argparse
import base64
import json
import os
import selectors
import subprocess
import sysconfig
import tempfile
import time
import tokenize
from pathlib import Path

import tiktoken

ENCODING = "o200k_base"
MODULE_COUNT = 30
LINES_PER_MODULE = 120
TIMEOUT = 20


def standard_library_snapshot(
    destination, stdlib=None, count=MODULE_COUNT, lines=LINES_PER_MODULE
):
    """Copy a sorted deterministic set of real stdlib Python source prefixes."""
    source_root = Path(stdlib or sysconfig.get_path("stdlib")).resolve()
    excluded = {"test", "tests", "site-packages", "dist-packages", "__pycache__"}
    candidates = []
    for path in source_root.rglob("*.py"):
        relative = path.relative_to(source_root)
        if (
            path.is_symlink()
            or any(part.startswith(".") or part in excluded for part in relative.parts)
            or path.name.startswith("test")
        ):
            continue
        try:
            with tokenize.open(path) as text_stream:
                content = text_stream.read()
        except (OSError, UnicodeError, SyntaxError):
            continue
        source_lines = content.splitlines(keepends=True)
        if len(source_lines) >= lines:
            candidates.append((relative.as_posix(), source_lines[:lines]))
    candidates.sort(key=lambda item: item[0])
    if len(candidates) < count:
        raise ValueError(f"need {count} stdlib .py files with at least {lines} lines")
    root = Path(destination)
    root.mkdir(parents=True, exist_ok=True)
    files = []
    for relative, source_lines in candidates[:count]:
        path = root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text("".join(source_lines), encoding="utf-8")
        files.append(path)
    return files


def read_args(path, since=None, lines=LINES_PER_MODULE):
    args = {"op": "read", "path": path, "start_line": 1, "end_line": lines}
    if since is not None:
        args["since"] = since
    return args


def response_text(message):
    """Extract exactly one MCP text content block from a tools/call result."""
    result = message.get("result")
    if not isinstance(result, dict) or result.get("isError"):
        raise ValueError("MCP tool call failed")
    content = result.get("content", [])
    texts = [item.get("text") for item in content if item.get("type") == "text"]
    if len(texts) != 1 or not isinstance(texts[0], str):
        raise ValueError("expected one MCP text result")
    return texts[0]


def reconstruct_view(text, previous_header, previous_body):
    """Rebuild the retained body from a full response or unchanged marker."""
    if text == "view unchanged\n":
        if previous_header is None or previous_body is None:
            raise ValueError("unchanged response without a prior view")
        return previous_header, previous_body
    header, separator, body = text.partition("\n")
    if not separator or not header.startswith("view:"):
        raise ValueError("missing view header")
    encoded = header.removeprefix("view:")
    if len(encoded) != 43 or any(
        char not in "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-"
        for char in encoded
    ):
        raise ValueError("invalid base64url view token")
    try:
        base64.urlsafe_b64decode(encoded + "=" * (-len(encoded) % 4))
    except (ValueError, base64.binascii.Error) as err:
        raise ValueError("invalid base64url view token") from err
    if previous_header is not None and previous_body is not None:
        if body == previous_body:
            raise ValueError("unchanged body should use the unchanged marker")
        if header == previous_header:
            raise ValueError("changed body needs a fresh view header")
    return header, body


def validate_raw(text, expected_body):
    if text != expected_body:
        raise ValueError("raw read body differs from source snapshot")
    return text


def token_counts(args, text, encoding):
    encoded_args = json.dumps(args, ensure_ascii=False, separators=(",", ":"))
    return {
        "args_tokens": len(encoding.encode_ordinary(encoded_args)),
        "response_tokens": len(encoding.encode_ordinary(text)),
    }


def scenario_totals(raw_counts, view_counts):
    def total(rows, field):
        return sum(row[field] for row in rows)

    if len(raw_counts) != len(view_counts) or not raw_counts:
        raise ValueError("missing paired reads")
    saved_90 = sum(
        10 * sum(view.values()) <= sum(raw.values())
        for raw, view in zip(raw_counts, view_counts, strict=True)
    )
    raw_args = total(raw_counts, "args_tokens")
    raw_responses = total(raw_counts, "response_tokens")
    view_args = total(view_counts, "args_tokens")
    view_responses = total(view_counts, "response_tokens")
    raw_total, view_total = raw_args + raw_responses, view_args + view_responses
    return {
        "reads_saving_at_least_90_percent": saved_90,
        "raw_requests": len(raw_counts),
        "view_requests": len(view_counts),
        "raw_args_tokens": raw_args,
        "raw_response_tokens": raw_responses,
        "view_args_tokens": view_args,
        "view_response_tokens": view_responses,
        "raw_args_plus_responses": raw_total,
        "view_args_plus_responses": view_total,
        "savings_percent": round(100 * (1 - view_total / raw_total), 2)
        if raw_total
        else 0,
    }


class MCPServer:
    def __init__(self, binary, root, home, *, cache=False, shell=False):
        env = {
            "PATH": os.environ.get("PATH", ""),
            "HOME": str(home),
            "TMPDIR": str(home),
            "TOKENSAVER_ANALYTICS": "off",
        }
        self.process = subprocess.Popen(
            [
                str(Path(binary).resolve()),
                "serve",
                "--inspect",
                *(["--allow-shell"] if shell else []),
                *([] if cache else ["--no-cache"]),
                "--root",
                str(root),
            ],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            env=env,
            bufsize=0,
        )
        self.selector = selectors.DefaultSelector()
        self.selector.register(self.process.stdout, selectors.EVENT_READ)
        self.buffer = bytearray()
        self.next_id = 1
        try:
            self.initialize()
        except BaseException:
            self.close()
            raise

    def initialize(self):
        init = self.request(
            "initialize",
            {
                "protocolVersion": "2025-03-26",
                "capabilities": {},
                "clientInfo": {"name": "tokensaver-view-replay", "version": "1"},
            },
        )
        if "result" not in init:
            raise ValueError("MCP initialization failed")
        self.notify("notifications/initialized", {})

    def _send(self, value):
        self.process.stdin.write(
            (json.dumps(value, separators=(",", ":")) + "\n").encode()
        )
        self.process.stdin.flush()

    def _line(self):
        deadline = time.monotonic() + TIMEOUT
        while True:
            newline = self.buffer.find(b"\n")
            if newline >= 0:
                line = bytes(self.buffer[:newline])
                del self.buffer[: newline + 1]
                return line
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not self.selector.select(remaining):
                raise TimeoutError("MCP server response timed out")
            chunk = os.read(self.process.stdout.fileno(), 65536)
            if not chunk:
                raise RuntimeError("MCP server closed stdout")
            self.buffer.extend(chunk)

    def request(self, method, params):
        request_id = self.next_id
        self.next_id += 1
        self._send(
            {"jsonrpc": "2.0", "id": request_id, "method": method, "params": params}
        )
        message = json.loads(self._line())
        if message.get("id") != request_id:
            raise ValueError("unexpected MCP response id")
        if "error" in message:
            raise ValueError(
                "MCP request error: " + str(message["error"].get("message", "unknown"))
            )
        return message

    def notify(self, method, params):
        self._send({"jsonrpc": "2.0", "method": method, "params": params})

    def call(self, args):
        message = self.request("tools/call", {"name": "condense", "arguments": args})
        return response_text(message)

    def close(self):
        if self.process.stdin and not self.process.stdin.closed:
            self.process.stdin.close()
        try:
            self.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()
        self.selector.close()
        self.process.stdout.close()


def source_range_body(path, lines=LINES_PER_MODULE):
    with path.open("r", encoding="utf-8", newline="") as stream:
        selected = stream.readlines()[:lines]
    return "".join(f"{number}: {line}" for number, line in enumerate(selected, 1))


def changed_body(path, lines=LINES_PER_MODULE):
    with path.open("r", encoding="utf-8", newline="") as stream:
        current = stream.readlines()[:lines]
    if len(current) < 60:
        raise ValueError("short source snapshot")
    ending = "\n" if current[59].endswith("\n") else ""
    current[59] = current[59].removesuffix("\n") + "  # replay changed" + ending
    return "".join(current)


def replay(server, root, files, repeats, encoding, change=False):
    raw_counts, view_counts = [], []
    changed = set()
    for path in files:
        relative = path.relative_to(root).as_posix()
        header = None
        retained_body = None
        for index in range(repeats):
            if change and index == repeats // 2 and path not in changed:
                path.write_text(changed_body(path), encoding="utf-8")
                changed.add(path)
            oracle_body = source_range_body(path)
            raw_args = read_args(relative)
            raw_text = server.call(raw_args)
            validate_raw(raw_text, oracle_body)
            raw_counts.append(token_counts(raw_args, raw_text, encoding))

            view_args = read_args(relative, "view" if index == 0 else header)
            view_text = server.call(view_args)
            header, retained_body = reconstruct_view(view_text, header, retained_body)
            if retained_body != oracle_body:
                raise ValueError("retained view differs from independent source oracle")
            view_counts.append(token_counts(view_args, view_text, encoding))
    if change and len(changed) != len(files):
        raise ValueError("not every file received its one-line change")
    return raw_counts, view_counts


def benchmark(binary, count=MODULE_COUNT):
    encoding = tiktoken.get_encoding(ENCODING)
    report = {
        "python": sysconfig.get_python_version(),
        "encoding": ENCODING,
        "files": count,
        "scenarios": {},
    }
    with tempfile.TemporaryDirectory(prefix="ts-view-replay-") as scratch:
        scratch_root = Path(scratch)
        root = scratch_root / "project"
        home = scratch_root / "home"
        home.mkdir()
        files = standard_library_snapshot(root, count=count)
        server = MCPServer(binary, root, home)
        try:
            for key, repeats, change in (
                ("one", 1, False),
                ("2_unchanged", 2, False),
                ("5_unchanged", 5, False),
                ("10_unchanged", 10, False),
                ("10_one_change_each_file", 10, True),
            ):
                raw, view = replay(
                    server, root, files, repeats, encoding, change=change
                )
                row = scenario_totals(raw, view)
                row["reads_per_file"] = repeats
                row["changed_files"] = count if change else 0
                row["changed_lines"] = count if change else 0
                report["scenarios"][key] = row
        finally:
            server.close()
    report["caveats"] = [
        "Counts include serialized tool arguments and response text; MCP framing, schemas, initialization, and client-side state are excluded.",
        "The corpus is the first sorted eligible standard-library modules in this Python installation, limited to 120 lines each.",
        "This is a transport/token accounting replay only; it does not measure model reasoning or answer quality.",
    ]
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    args = parser.parse_args()
    print(json.dumps(benchmark(args.binary), indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
