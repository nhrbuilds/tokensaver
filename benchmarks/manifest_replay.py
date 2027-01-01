"""Offline MCP checks on installed public package manifests. No agent sessions."""

import argparse
import hashlib
import json
import re
import tempfile
import tomllib
from contextlib import closing
from pathlib import Path
from statistics import median
from urllib.parse import quote

import tiktoken
import view_replay
import yaml


def leaves(value, path=()):
    if isinstance(value, dict):
        for key, item in value.items():
            yield from leaves(item, (*path, key))
    elif isinstance(value, list):
        for i, item in enumerate(value):
            yield from leaves(item, (*path, i))
    elif path:
        yield path, value


def yaml_leaves(node, path=(), depth=0, seen=None):
    if depth > 64:
        raise ValueError("too deep")
    if seen is None:
        seen = set()
    if id(node) in seen:
        return
    seen.add(id(node))
    if isinstance(node, yaml.MappingNode):
        for k, v in node.value:
            if isinstance(k, yaml.ScalarNode):
                yield from yaml_leaves(v, (*path, k.value), depth + 1, seen)
    elif isinstance(node, yaml.SequenceNode):
        for i, v in enumerate(node.value):
            yield from yaml_leaves(v, (*path, i), depth + 1, seen)
    elif path and isinstance(node, yaml.ScalarNode) and node.value:
        yield (
            path,
            (
                node.start_mark.line + 1,
                node.end_mark.line + int(node.end_mark.column > 0),
            ),
        )


def pointer(path):
    return "/" + "/".join(str(x).replace("~", "~0").replace("/", "~1") for x in path)


def candidates(kind, root):
    if kind == "json":
        yield from root.rglob("package.json")
    elif kind == "toml":
        yield from root.glob("*/Cargo.toml")
    else:
        for ext in ("*.yml", "*.yaml"):
            yield from root.rglob(".github/workflows/" + ext)


def fixtures(kind, root):
    items = {}
    for p in sorted(candidates(kind, root)):
        if (
            p.is_symlink()
            or not p.is_file()
            or not p.resolve().is_relative_to(root)
            or not 0 < p.stat().st_size <= 512 * 1024
        ):
            continue
        source = p.read_bytes()
        items.setdefault(hashlib.sha256(source).hexdigest(), p)
    for digest, path in sorted(items.items())[:120]:
        raw = path.read_bytes()
        if hashlib.sha256(raw).hexdigest() != digest:
            raise ValueError("fixture changed")
        content = raw.decode()
        if kind == "yaml":
            options = list(yaml_leaves(yaml.compose(content, Loader=yaml.BaseLoader)))
        elif kind == "toml":
            # Reparse the excerpt by itself. An array of tables cannot
            # retain indices when preceding tables have been removed.
            options = [
                (p, v)
                for p, v in leaves(tomllib.loads(content))
                if all(isinstance(x, str) for x in p)
            ]
        else:
            options = list(leaves(json.loads(content)))
        if not options:
            raise ValueError("no scalar in " + digest)
        path, want = options[int(digest, 16) % len(options)]
        yield digest, content, path, want


def check(kind, content, path, want, text):
    prefix = f'Data only. "settings.{kind}"'
    if not text.startswith(prefix):
        raise ValueError("wrong file")
    rest = text[len(prefix) :]
    if kind == "json":
        if not rest.startswith("\n> "):
            raise ValueError("missing JSON value")
        data = "\n".join(line[2:] for line in rest.split("\n") if line.startswith("> "))
        value = json.loads(data)
        if type(value) is not type(want) or value != want:
            raise ValueError("incorrect JSON evidence")
        return
    parts = []
    lines = content.split("\n")
    if not rest.startswith(":"):
        raise ValueError("missing source label")
    while rest:
        m = re.match(r"[:L]([0-9]+)-([0-9]+)\n", rest)
        if not m:
            raise ValueError("wrong source label")
        first, last = map(int, m.groups())
        if not 1 <= first <= last <= len(lines):
            raise ValueError("invalid range")
        span = lines[first - 1 : last]
        expected = m[0] + "\n".join("> " + line for line in span) + "\n"
        if not rest.startswith(expected):
            raise ValueError("wrong lines")
        rest = rest[len(expected) :]
        if kind == "yaml" and not first <= want[0] <= want[1] <= last:
            raise ValueError("missing YAML scalar")
        parts.extend(span)
    if kind == "toml":
        value = tomllib.loads("\n".join(parts))
        for key in path:
            value = value[key]
        if type(value) is not type(want) or value != want:
            raise ValueError("wrong TOML value")


def study(binary, kind, source):
    enc = tiktoken.get_encoding("o200k_base")

    def count(s):
        return len(enc.encode_ordinary(s))

    files = []
    sensitive = 0
    rows = []
    with tempfile.TemporaryDirectory(prefix="ts-manifest-") as folder:
        root, home = Path(folder) / "fixture", Path(folder) / "home"
        root.mkdir()
        home.mkdir()
        with closing(view_replay.MCPServer(binary, root, home)) as server:
            for digest, content, path, want in fixtures(kind, source):
                files.append(digest)
                name = "settings." + kind
                (root / name).write_bytes(content.encode())
                query = (
                    name + "#" + quote(pointer(path), safe="/@-_~").replace(".", "%2E")
                )
                args = {"op": "brief", "task": query}
                answer = server.request(
                    "tools/call", {"name": "condense", "arguments": args}
                )
                passed = not answer["result"].get("isError")
                text = answer["result"]["content"][0]["text"]
                if passed:
                    check(kind, content, path, want, view_replay.response_text(answer))
                elif "sensitive" in text.lower():
                    sensitive += 1
                baseline = count("cat " + name) + count(content)
                cost = count(json.dumps(args, separators=(",", ":"))) + count(text)
                rows.append((baseline, cost if passed else cost + baseline, passed))
    return report(rows, files, sensitive)


def report(rows, files, sensitive):
    before = sum(r[0] for r in rows)
    after = sum(r[1] for r in rows)
    if before == 0:
        raise ValueError("no inputs")
    return {
        "files": len(rows),
        "corpus": hashlib.sha256("".join(files).encode()).hexdigest(),
        "verified": sum(r[2] for r in rows),
        "refused": sum(not r[2] for r in rows),
        "sensitive": sensitive,
        "baseline": before,
        "prepared": after,
        "saved": round(100 * (1 - after / before), 2),
        "median": round(median(100 * (1 - b / a) for a, b, _ in rows), 2),
        "smaller": sum(b < a for a, b, _ in rows),
        "reached_90": sum(b * 10 <= a for a, b, _ in rows),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    for name in ("json", "toml", "yaml"):
        parser.add_argument("--" + name, type=Path, required=True)
    args = parser.parse_args()
    print(
        json.dumps(
            {
                k: study(
                    args.binary.resolve(strict=True),
                    k,
                    getattr(args, k).resolve(strict=True),
                )
                for k in ("json", "toml", "yaml")
            },
            indent=2,
        )
    )
