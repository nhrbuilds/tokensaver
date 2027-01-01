"""Check exact incremental results against numbered source and ordinary MCP reads."""

import argparse
import base64
import hashlib
import json
import sysconfig
import tempfile
from collections import Counter
from contextlib import closing
from pathlib import Path

import tiktoken
from view_replay import (
    ENCODING,
    MODULE_COUNT,
    MCPServer,
    scenario_totals,
    standard_library_snapshot,
    token_counts,
)


def lines(text):
    parts = text.split("\n")
    return [line + "\n" for line in parts[:-1]] + ([parts[-1]] if parts[-1] else [])


def revision(text):
    digest = hashlib.sha256()
    for line in lines(text):
        digest.update(hashlib.sha256(line.encode()).digest())
    return "delta:" + base64.urlsafe_b64encode(digest.digest()).decode().rstrip("=")


def reconstruct(result, previous):
    """Decode a wire result independently, verifying both retained and new content."""
    if previous is not None and revision(previous[1]) != previous[0]:
        raise ValueError("wrong base")
    if result == "delta unchanged\n" and previous is not None:
        return previous
    head, newline, body = result.partition("\n")
    tag, _, mode = head.partition(" ")
    if not newline or not tag.startswith("delta:"):
        raise ValueError("missing delta header")
    if mode == "edits" and previous is not None:
        rows = lines(previous[1])
        edits = json.loads(body)
        if not isinstance(edits, list) or not edits:
            raise ValueError("missing edits")
        limit = len(rows)
        for edit in reversed(edits):
            if not isinstance(edit, list) or len(edit) != 3:
                raise ValueError("expected a line, count and insertion")
            at, delete, insert = edit
            if (
                type(at) is not int
                or type(delete) is not int
                or not isinstance(insert, str)
                or at < 1
                or delete < 0
                or at - 1 + delete > limit
            ):
                raise ValueError("bad edit range")
            limit = at - 1
            rows[limit : limit + delete] = lines(insert)
        body = "".join(rows)
    elif mode != "full":
        raise ValueError("expected a full result or edits with a retained base")
    if revision(body) != tag:
        raise ValueError("wrong revision after decoding")
    return tag, body


def replay(server, root, files, encoding, repeats, shift, changes, batch_size=1):
    raw, delta = [], []
    kinds = Counter()
    count = 100 if batch_size == 1 else 50
    for offset in range(0, len(files), batch_size):
        group = files[offset : offset + batch_size]
        originals = [path.read_bytes() for path in group]
        sources = [lines(data.decode()) for data in originals]
        previous = None
        for step in range(repeats):
            start = shift * step
            if changes and step:
                which = (step - 1) % batch_size
                for j in range(changes):
                    index = start + ((step * 11 + j * 7) % count)
                    sources[which][index] = (
                        f"# replay step {step} at line {index + 1}\n"
                    )
                group[which].write_bytes("".join(sources[which]).encode())
            selections, rendered = [], []
            for path, src in zip(group, sources, strict=True):
                relative = path.relative_to(root).as_posix()
                selections.append(
                    {
                        "path": relative,
                        "start_line": start + 1,
                        "end_line": start + count,
                    }
                )
                if batch_size > 1:
                    rendered.append(json.dumps(relative) + "\n")
                rendered.extend(
                    f"{i + 1}: {src[i]}" for i in range(start, start + count)
                )
            args = (
                dict(op="read", **selections[0])
                if batch_size == 1
                else {"op": "batch", "files": selections}
            )
            oracle = "".join(rendered)
            plain = server.call(args)
            if plain != oracle:
                raise ValueError("numbered selection differs from source")
            raw.append(token_counts(args, plain, encoding))
            request = dict(args, since=previous[0] if previous else "delta")
            reply = server.call(request)
            previous = reconstruct(reply, previous)
            if previous[1] != oracle:
                raise ValueError("reconstructed delta differs from source")
            kinds[reply.partition("\n")[0].split(" ")[1]] += 1
            delta.append(token_counts(request, reply, encoding))
        for path, original in zip(group, originals, strict=True):
            path.write_bytes(original)
    totals = scenario_totals(raw, delta)
    return {
        **{k.replace("view_", "delta_"): v for k, v in totals.items()},
        "responses": dict(kinds),
        "lines_per_file": count,
        "files_per_request": batch_size,
        "requests_per_group": repeats,
    }


def benchmark(binary):
    enc = tiktoken.get_encoding(ENCODING)
    scenarios = {}
    with tempfile.TemporaryDirectory(prefix="ts-delta-") as tmp:
        root = Path(tmp) / "src"
        home = Path(tmp) / "home"
        home.mkdir()
        files = standard_library_snapshot(root)
        with closing(MCPServer(binary, root, home, cache=True)) as server:
            for name, repeats, shift, changes in [
                ("cold", 1, 0, 0),
                ("one_edit_twice", 2, 0, 1),
                ("one_edit_five", 5, 0, 1),
                ("one_edit_ten", 10, 0, 1),
                ("one_edit_twenty", 20, 0, 1),
                ("slide_two_ten", 10, 2, 0),
                ("slide_two_and_edit_ten", 10, 2, 1),
                ("rewrite_half_five", 5, 0, 50),
                ("rewrite_all_five", 5, 0, 100),
            ]:
                scenarios[name] = replay(
                    server, root, files, enc, repeats, shift, changes
                )
            for repeats in (2, 5, 10):
                scenarios[f"three_files_one_edit_{repeats}"] = replay(
                    server, root, files, enc, repeats, 0, 1, batch_size=3
                )
    return {
        "python": sysconfig.get_python_version(),
        "encoding": ENCODING,
        "files": MODULE_COUNT,
        "scenarios": scenarios,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    print(json.dumps(benchmark(parser.parse_args().binary), indent=2, sort_keys=True))
