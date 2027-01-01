"""Offline token and exact-diff comparison for numbered patch proposals."""

import argparse
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

import edits


def cases(include_new=False):
    result = [*edits.CASES, edits.MIGRATION]
    if include_new:
        import new_edits

        result.extend(new_edits.CASES)
    return result


def base_from_prompt(prompt):
    match = re.search(r'\["([0-9a-f]{20})",', prompt)
    if not match:
        raise ValueError("prompt omitted proposal base")
    return match.group(1)


def line_range(source, old_lines):
    lines = source.splitlines()
    matches = [
        index
        for index in range(len(lines) - len(old_lines) + 1)
        if lines[index : index + len(old_lines)] == old_lines
    ]
    if not old_lines or len(matches) != 1:
        raise ValueError("reference edit block must be unique")
    first = matches[0] + 1
    return first, first + len(old_lines) - 1


def reference_replies(case, root, base):
    legacy, numbered = [base], [base]
    for target, edit in enumerate(case.edits, 1):
        source = (root / edit.filename).read_text(encoding="utf-8")
        old = edit.before.splitlines()
        new = edit.after.splitlines()
        legacy.append([target, old, new])
        first, last = line_range(source, old)
        numbered.append([target, first, last, new])
    return json.dumps(legacy), json.dumps(numbered)


def _run(binary, root, home, operation, numbered, task=None, paths=(), reply=""):
    args = [str(Path(binary).resolve()), "patch", operation]
    if numbered:
        args.append("--numbered")
    if task is not None:
        args.extend(("--task", task))
    args.extend(paths)
    env = {
        "PATH": os.environ.get("PATH", os.defpath),
        "HOME": str(home),
        "TOKENSAVER_ANALYTICS": "off",
    }
    return subprocess.run(
        args,
        cwd=root,
        env=env,
        input=reply.encode(),
        capture_output=True,
        check=False,
        timeout=30,
    )


def _tokens(encoding, text):
    return len(encoding.encode_ordinary(text))


def run_case(binary, case, encoding):
    with tempfile.TemporaryDirectory(prefix="ts-numbered-replay-") as temp:
        root = Path(temp) / "project"
        home = Path(temp) / "home"
        root.mkdir()
        home.mkdir()
        for edit in case.edits:
            path = root / edit.filename
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(edit.source, encoding="utf-8")
        paths = [edit.filename for edit in case.edits]
        task = edits.task_for(case)
        prompts = {}
        replies = {}
        diffs = {}
        for mode in ("legacy", "numbered"):
            numbered = mode == "numbered"
            prompt_result = _run(
                binary, root, home, "prompt", numbered, task=task, paths=paths
            )
            if prompt_result.returncode:
                raise ValueError(f"{case.name} {mode} prompt failed")
            prompt = prompt_result.stdout.decode()
            base = base_from_prompt(prompt)
            legacy_reply, numbered_reply = reference_replies(case, root, base)
            reply = numbered_reply if numbered else legacy_reply
            diff_result = _run(
                binary,
                root,
                home,
                "diff",
                numbered,
                paths=paths,
                reply=reply,
            )
            if diff_result.returncode:
                raise ValueError(f"{case.name} {mode} diff failed")
            prompts[mode] = prompt
            replies[mode] = reply
            diffs[mode] = diff_result.stdout

        if diffs["legacy"] != diffs["numbered"]:
            raise ValueError(f"{case.name} rendered diffs differ")
        counts = {
            mode: {
                "prompt_tokens": _tokens(encoding, prompts[mode]),
                "reply_tokens": _tokens(encoding, replies[mode]),
            }
            for mode in ("legacy", "numbered")
        }
        for row in counts.values():
            row["total_tokens"] = row["prompt_tokens"] + row["reply_tokens"]
        return {
            "case": case.name,
            "files": len(paths),
            "edits": len(case.edits),
            "diff_equal": True,
            "legacy": counts["legacy"],
            "numbered": counts["numbered"],
            "tokens_saved": counts["legacy"]["total_tokens"]
            - counts["numbered"]["total_tokens"],
        }


def measure(binary, include_new=False, encoding=None):
    if encoding is None:
        import tiktoken

        encoding = tiktoken.get_encoding("o200k_base")
    selected = cases(include_new)
    rows = [run_case(binary, case, encoding) for case in selected]
    totals = {}
    for mode in ("legacy", "numbered"):
        totals[mode] = {
            field: sum(row[mode][field] for row in rows)
            for field in ("prompt_tokens", "reply_tokens", "total_tokens")
        }
    return {
        "encoding": "o200k_base",
        "cases": len(rows),
        "diffs_equal": all(row["diff_equal"] for row in rows),
        "totals": totals,
        "tokens_saved": totals["legacy"]["total_tokens"]
        - totals["numbered"]["total_tokens"],
        "rows": rows,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--new-edits", action="store_true")
    args = parser.parse_args()
    print(json.dumps(measure(args.binary, args.new_edits), indent=2, sort_keys=True))
