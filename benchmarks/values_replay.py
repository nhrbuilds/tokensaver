"""Replay the same manifest paths with exact scalar requests over stdio.

Use only public package roots. Keep aggregate measurements and corpus
identifiers, never contents or individual settings.
"""

import argparse
import hashlib
import json
import tempfile
from contextlib import closing
from pathlib import Path
from urllib.parse import quote

import manifest_replay as base
import tiktoken
import view_replay
import yaml


def yaml_expected(content, path):
    # Walk by the independent parser's source keys, preserving quoted strings.
    node = yaml.compose(content, Loader=yaml.BaseLoader)
    for key in path:
        if isinstance(node, yaml.SequenceNode):
            node = node.value[key]
        else:
            (node,) = [v for k, v in node.value if k.value == key]
    if node.style is None:
        try:
            return json.loads(node.value)
        except ValueError:
            pass
    return node.value


def verify(text, expected):
    values = json.loads(text)
    if type(values) is not list or len(values) != len(expected):
        raise ValueError("wrong setting count")
    if any(
        type(a) is not type(b) or a != b for a, b in zip(values, expected, strict=True)
    ):
        raise ValueError("setting value or type changed")


def query(server, args):
    reply = server.request("tools/call", {"name": "condense", "arguments": args})
    result = reply["result"]
    if len(result["content"]) != 1:
        raise ValueError("expected a single reply")
    return not result.get("isError"), result["content"][0]["text"]


def study(binary, kind, source):
    enc = tiktoken.get_encoding("o200k_base")

    def count(text):
        return len(enc.encode_ordinary(text))

    def cost(args, text):
        return count(json.dumps(args, separators=(",", ":"))) + count(text)

    rows = []
    files = []
    sensitive = 0
    brief_cost = raw_bytes = output_tokens = direct_tokens = 0
    with tempfile.TemporaryDirectory(prefix="ts-settings-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        with closing(view_replay.MCPServer(binary, root, home)) as server:
            for digest, content, path, want in base.fixtures(kind, source):
                files.append(digest)
                name = "settings." + kind
                (root / name).write_bytes(content.encode())
                selector = (
                    name
                    + "#"
                    + quote(base.pointer(path), safe="/@-_~").replace(".", "%2E")
                )
                brief = {"op": "brief", "task": selector}
                args = {"op": "select", "name": "values", "args": [selector]}
                verified, evidence = query(server, brief)
                success, text = query(server, args)
                if verified:
                    base.check(kind, content, path, want, evidence)
                if success:
                    verify(
                        text, [yaml_expected(content, path) if kind == "yaml" else want]
                    )
                    if "sensitive" in evidence.lower() and not verified:
                        raise ValueError("inconsistent sensitive content handling")
                elif "sensitive" in text.lower():
                    sensitive += 1
                raw = count(content)
                baseline = count("cat " + name) + raw
                # Debit full retrieval on every refusal. This is an accounting
                # penalty only. Never send refused material to a client.
                rows.append(
                    (baseline, cost(args, text) + (0 if success else baseline), success)
                )
                brief_cost += cost(brief, evidence) + (0 if verified else baseline)
                raw_bytes += len(content.encode())
                direct_tokens += raw
                output_tokens += count(text) + (0 if success else raw)
    return {
        **base.report(rows, files, sensitive),
        "brief": brief_cost,
        "raw_bytes": raw_bytes,
        "original_output": direct_tokens,
        "returned_output": output_tokens,
    }


def grouped(binary, roots):
    """Use matched fixture positions for one three-file question at a time."""
    enc = tiktoken.get_encoding("o200k_base")
    rows, files = [], []
    sensitive = individual = 0

    def count(text):
        return len(enc.encode_ordinary(text))

    with tempfile.TemporaryDirectory(prefix="ts-triples-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        corpora = [base.fixtures(k, r) for k, r in roots.items()]
        with closing(view_replay.MCPServer(binary, root, home)) as server:
            for triple in zip(*corpora, strict=True):
                names, keys, want, ids = [], [], [], []
                raw = 0
                for kind, (digest, content, path, expected) in zip(
                    roots, triple, strict=True
                ):
                    name = "settings." + kind
                    (root / name).write_bytes(content.encode())
                    ids.append(digest)
                    names.append(name)
                    keys.append(
                        name
                        + "#"
                        + quote(base.pointer(path), safe="/@-_~").replace(".", "%2E")
                    )
                    want.append(
                        yaml_expected(content, path) if kind == "yaml" else expected
                    )
                    raw += count(content)
                files.append(hashlib.sha256("".join(ids).encode()).hexdigest())
                args = {"op": "select", "name": "values", "args": keys}
                success, text = query(server, args)
                if success:
                    verify(text, want)
                    individual += len(keys)
                elif "sensitive" in text.lower():
                    sensitive += 1
                baseline = count("cat " + " ".join(names)) + raw
                cost = count(json.dumps(args, separators=(",", ":"))) + count(text)
                rows.append((baseline, cost if success else cost + baseline, success))
    if individual != sum(len(roots) for _, _, ok in rows if ok):
        raise ValueError("incomplete response")
    return {**base.report(rows, files, sensitive), "scalars_verified": individual}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    kinds = ("json", "toml", "yaml")
    for kind in kinds:
        parser.add_argument("--" + kind, type=Path, required=True)
    opts = parser.parse_args()
    binary = opts.binary.resolve(strict=True)
    roots = {k: getattr(opts, k).resolve(strict=True) for k in kinds}
    results = {k: study(binary, k, root) for k, root in roots.items()}
    results["triples"] = grouped(binary, roots)
    print(json.dumps(results, indent=2))
