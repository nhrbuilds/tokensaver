"""Check two named files against independent syntax trees. No model calls."""

import argparse
import ast
import hashlib
import json
import os
import subprocess
import sys
import sysconfig
import tempfile
import tokenize
from collections import Counter, defaultdict
from contextlib import closing
from pathlib import Path

import pack_replay
import source_questions as src
import tiktoken
import view_replay
from related_replay import named_complete


def go_sources(root):
    src.materialize(root, src.REV)
    data = {}
    spans = defaultdict(list)
    for (path, name), offsets in src.queries(root).items():
        if path not in data:
            data[path] = (root / path).read_bytes()
        raw = data[path]
        for a, b in offsets:
            spans[path, name].append((raw.count(b"\n", 0, a) + 1, raw[a:b].decode()))
    return {p: raw.decode() for p, raw in data.items()}, spans


def python_sources(root):
    data = {}
    spans = defaultdict(list)
    for path in sorted(Path(sysconfig.get_path("stdlib")).glob("*.py")):
        if not path.is_file() or path.is_symlink():
            continue
        with tokenize.open(path) as f:
            text = f.read()
        (root / path.name).write_text(text)
        data[path.name] = text
        lines = text.split("\n")
        for node in ast.walk(ast.parse(text)):
            if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
                first = min([node.lineno, *(d.lineno for d in node.decorator_list)])
                body = "\n".join(lines[first - 1 : node.end_lineno])
                spans[path.name, node.name].append((first, body))
    return data, spans


def sample(spans, limit=200):
    # Pair opposite halves in file/name order. No selection by file size,
    # successful parsing in TokenSaver, compression or expected answer.
    keys = sorted(spans)
    half = len(keys) // 2
    pairs = [
        (a, b)
        for a, b in zip(keys[:half], keys[-half:])
        if a[0] != b[0] and a[1] != b[1]
    ]
    n = min(limit, len(pairs))
    if not n:
        raise ValueError("no distinct pairs")
    return [pairs[(2 * i + 1) * len(pairs) // (2 * n)] for i in range(n)]


def complete(draft, pairs, data, spans):
    names = [name for path, name in pairs]
    for i, (path, _) in enumerate(pairs):
        source = data[path]
        expected = [r for name in names for r in spans.get((path, name), ())]
        expected += [
            (n, line)
            for n, line in enumerate(source.split("\n"), 1)
            if any(name in line for name in names)
        ]
        if not expected:
            raise ValueError("no reference data")
        part = draft
        if i + 1 < len(pairs):
            part, sep, _ = draft.partition("\nFile " + json.dumps(pairs[i + 1][0]))
            if not sep:
                return False
        if not named_complete(part, path, source, expected):
            return False
    return True


def retry_pages(server, args, enc, *, on_error=None, counter=view_replay.token_counts):
    args = dict(args, since="page")
    parts = []
    cost = 0
    for calls in range(1, 101):
        reply = server.request("tools/call", {"name": "condense", "arguments": args})
        error = reply["result"].get("isError")
        body = (
            reply["result"]["content"][0]["text"]
            if error
            else view_replay.response_text(reply)
        )
        cost += sum(counter(args, body, enc).values())
        if error:
            if on_error:
                on_error(body)
            return None, cost, calls
        header, _, data = body.partition("\n")
        if header.startswith("page:") and data:
            parts.append(data)
            args["since"] = header
        elif header == "page end":
            return "".join(parts) + data, cost, calls
        elif calls == 1 and not header.startswith("page:"):
            return body, cost, calls
        else:
            raise ValueError("invalid page sequence")
    raise ValueError("too many pages")


def measure(binary, root, data, spans, enc, server):
    def tokens(s):
        return len(enc.encode_ordinary(s))

    pairs = sample(spans)
    full, used, failed = [], [], Counter()
    mcp, mcp_failed = [], Counter()
    retries, retry_failed, extra_calls = [], Counter(), 0
    sizes = {p: tokens(data[p]) for pair in pairs for p, _ in pair}
    env = {"PATH": os.environ["PATH"], "HOME": str(root), "TOKENSAVER_ANALYTICS": "off"}
    for pair in pairs:
        (p, a), (q, b) = pair
        task = f"Compare the implementations of `{a}` in {p} and `{b}` in {q}."
        before = sizes[p] + sizes[q] + tokens(task)
        r = subprocess.run(
            [binary, "brief", "--auto", "--task", task],
            cwd=root,
            env=env,
            text=True,
            capture_output=True,
            timeout=30,
            check=False,
        )
        suffix = "\nTask\n" + task + "\n"
        cost = tokens(r.stdout) + tokens(r.stderr)
        reason = None
        if r.returncode:
            if r.stdout:
                raise ValueError("partial draft")
            reason = next(
                (x for x in ("sensitive", "budget") if x in r.stderr.lower()), "other"
            )
        elif not r.stdout.endswith(suffix):
            raise ValueError("changed task")
        elif not complete(r.stdout.removesuffix(suffix), pair, data, spans):
            reason = "incomplete"
        if reason:
            failed[reason] += 1
            cost += before
        full.append(before)
        used.append(cost)

        args = {"op": "brief", "task": task}
        reply = server.request("tools/call", {"name": "condense", "arguments": args})
        reason = None
        if reply["result"].get("isError"):
            body = reply["result"]["content"][0]["text"]
            reason = next(
                (x for x in ("sensitive", "budget") if x in body.lower()), "other"
            )
        else:
            body = view_replay.response_text(reply)
            if not complete(body, pair, data, spans):
                reason = "incomplete"
        charge = sum(view_replay.token_counts(args, body, enc).values())
        if reason:
            mcp_failed[reason] += 1
        mcp.append(charge + (before if reason else 0))
        if reason == "budget" and "since=page" in body:
            joined, extra, calls = retry_pages(server, args, enc)
            charge += extra
            extra_calls += calls
            if joined is not None:
                reason = None if complete(joined, pair, data, spans) else "incomplete"
        if reason:
            retry_failed[reason] += 1
            charge += before
        retries.append(charge)
    corpus = [
        (p, n, hashlib.sha256(data[p].encode()).hexdigest())
        for pair in pairs
        for p, n in pair
    ]
    return {
        "corpus": hashlib.sha256(json.dumps(corpus).encode()).hexdigest(),
        "questions": len(pairs),
        "complete": len(pairs) - sum(failed.values()),
        "failures": dict(failed),
        **pack_replay.score(full, used),
        "with_page_retries": {
            "complete": len(pairs) - sum(retry_failed.values()),
            "failures": dict(retry_failed),
            "extra_calls": extra_calls,
            **pack_replay.score(full, retries),
        },
        "mcp": {
            "complete": len(pairs) - sum(mcp_failed.values()),
            "failures": dict(mcp_failed),
            **pack_replay.score(full, mcp),
        },
    }


def run(binary):
    enc = tiktoken.get_encoding("o200k_base")
    report = {"revision": src.REV, "python": sys.version.split()[0]}
    for name, setup in (("go", go_sources), ("python_stdlib", python_sources)):
        with tempfile.TemporaryDirectory(prefix="ts-paired-") as tmp:
            root = Path(tmp)
            data, spans = setup(root)
            home = root / ".profile"
            home.mkdir()
            with closing(view_replay.MCPServer(binary, root, home)) as server:
                report[name] = measure(binary, root, data, spans, enc, server)
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    print(json.dumps(run(parser.parse_args().binary.resolve(strict=True)), indent=2))
