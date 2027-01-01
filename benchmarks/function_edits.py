"""Run two-file edit checks locally. Only --run spends quota on disposable projects."""

import argparse
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

import edits
import numbered_replay
import repairs
import sessions
import standalone
import tiktoken
from replacement_sessions import RULES

FUNCTIONS = {
    "shipping": ("price", "checkout"),
    "retry": ("delay", "retry"),
    "labels": ("collect", "contains"),
    "pagination": ("pageOffset", "pageCount"),
}


def fixture(case, root):
    # Keep the original failing functions and tests. Put unrelated functions
    # on both sides so neither end of the file contains the requested lines.
    untouched = {}
    for i, file in enumerate(case.edits):
        lang = Path(file.filename).suffix
        start = file.source.index(
            {".py": "def ", ".php": "function ", ".js": "exports."}[lang]
        )

        def other(j, i=i, lang=lang):
            symbol = f"convert_{i}_{j}"
            if lang == ".py":
                return f"def {symbol}(value):\n    return value + {j * 7}\n\n"
            var = "$value" if lang == ".php" else "value"
            return f"function {symbol}({var}) {{\n  return {var} + {j * 7};\n}}\n\n"

        prefix = file.source[:start] + "".join(other(j) for j in range(60))
        suffix = "\n" + "".join(other(j) for j in range(60, 120))
        path = root / file.filename
        path.write_text(prefix + file.source[start:] + suffix)
        untouched[file.filename] = (prefix, suffix)
    return untouched


def intact(root, case, untouched):
    if not edits.expected_files(root, case):
        return False
    for path, (prefix, suffix) in untouched.items():
        data = (root / path).read_bytes()
        if not data.startswith(prefix.encode()) or not data.endswith(suffix.encode()):
            return False
    return True


def git_apply(root, home, body):
    for options in (["--check"], []):
        p = subprocess.run(
            ["git", "apply", *options, "-"],
            check=False,
            input=body,
            cwd=root,
            text=True,
            env={**sessions.isolated_env(home), "GIT_CONFIG_NOSYSTEM": "1"},
            capture_output=True,
            timeout=10,
        )
        if p.returncode:
            return False
    return True


def reference(case, root, prompt):
    structured = case.agent == "codex"
    base = (
        prompt.splitlines()[0].split()[2]
        if structured
        else numbered_replay.base_from_prompt(prompt)
    )
    _, raw = numbered_replay.reference_replies(case, root, base)
    if not structured:
        return raw
    changes = [
        {"target": target, "first": first, "last": last, "new": new}
        for target, first, last, new in json.loads(raw)[1:]
    ]
    return json.dumps({"base": base, "edits": changes})


def usage_from_send(agent, log):
    rows = re.findall(
        rf"^{agent} reported (\d+) tokens \((\d+) input including (\d+) cache reads, (\d+) output\)$",
        log,
        re.MULTILINE,
    )
    if len(rows) != 1:
        raise ValueError("missing or ambiguous session usage")
    total, sent, cached, answer = map(int, rows[0])
    if total != sent + answer or cached > sent:
        raise ValueError("inconsistent usage")
    return {"input": sent, "cache_read": cached, "output": answer, "total": total}


def trial(binary, case, prepared=True, live=False):
    with tempfile.TemporaryDirectory(prefix="ts-functions-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        untouched = fixture(case, root)
        before = repairs.digest(root)
        targets = [e.filename for e in case.edits]
        names = FUNCTIONS[case.name]
        task = (
            edits.task_for(case)
            + " Edit only the function bodies of "
            + " and ".join(names)
            + "."
        )
        agent = case.agent
        row = {
            "case": case.name,
            "agent": agent,
            "model": repairs.MODELS[agent],
            "fixture": before,
            "prepared": prepared,
            "effort": "low",
        }
        selection = [arg for name in names for arg in ("--within", name)]
        ask = [
            binary,
            "ask",
            agent,
            "--task",
            task,
            *[arg for t in targets for arg in ("--edit", t)],
        ]
        local = {
            "cwd": root,
            "env": sessions.isolated_env(home),
            "capture_output": True,
            "text": True,
            "timeout": 30,
        }
        if not live:
            if not prepared or edits.verify(root, case):
                raise ValueError("expected failing original")
            plain = subprocess.run([*ask, "--preview"], check=False, **local)
            if plain.returncode == 0 or plain.stdout or "budget" not in plain.stderr:
                raise ValueError("expected full-file refusal")
        applied = False
        if prepared:
            preview = subprocess.run(
                [*ask, *selection, "--preview"], check=True, **local
            )
            prompt = preview.stdout
            if "convert_" in prompt or any(
                not all("|" + line + "\n" in prompt for line in e.before.splitlines())
                for e in case.edits
            ):
                raise ValueError("unexpected selection")
            if live:
                review = re.findall(r"--send ([0-9a-f]{32})\b", preview.stderr)
                if len(review) != 1:
                    raise ValueError("missing review ID")
                result = subprocess.run(
                    [*ask, *selection, "--send", review[0]],
                    check=False,
                    cwd=root,
                    env={
                        "HOME": str(Path.home()),
                        "PATH": os.environ["PATH"],
                        "LANG": "C.UTF-8",
                        "TOKENSAVER_ANALYTICS": "off",
                        "DISABLE_AUTOUPDATER": "1",
                    },
                    capture_output=True,
                    text=True,
                    timeout=320,
                )
                row.update(usage_from_send(agent, result.stderr))
            else:
                env = local["env"]
                enc = tiktoken.get_encoding("o200k_base")
                flags = ["--structured"] if agent == "codex" else []
                full = subprocess.check_output(
                    [
                        binary,
                        "patch",
                        "prompt",
                        *flags,
                        "--task",
                        task,
                        "--max-chars",
                        "262144",
                        "--max-lines",
                        "10000",
                        *targets,
                    ],
                    cwd=root,
                    text=True,
                    env=env,
                    timeout=20,
                )
                row.update(
                    full=len(enc.encode_ordinary(full)),
                    selected=len(enc.encode_ordinary(prompt)),
                )
                result = subprocess.run(
                    [binary, "patch", "diff", *flags, *selection, *targets],
                    check=False,
                    input=reference(case, root, prompt),
                    **local,
                )
            if repairs.digest(root) != before:
                raise ValueError("proposal changed a file")
            if result.returncode == 0:
                applied = git_apply(root, home, result.stdout)
            elif result.stdout:
                raise ValueError("partial diff")
        else:
            prompt = task + " Edit the files in place and reply briefly."
            cmd = standalone.native_command(agent, home, RULES, edit=True)
            metrics = standalone.run_client(cmd, agent, root, prompt)
            metrics.pop("answer")
            row.update(metrics)
            applied = repairs.digest(root) != before
        kept = intact(root, case, untouched)
        passed = applied and kept and edits.verify(root, case)
        if not live and not passed:
            raise ValueError("reference failed: " + case.name)
        return dict(
            row,
            prompt_bytes=len(prompt.encode()),
            applied=applied,
            unchanged_outside=kept,
            passed=passed,
        )


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", required=True, type=Path)
    p.add_argument(
        "--run",
        choices=["codex", "claude"],
        help="spend quota on two pairs of edit sessions",
    )
    args = p.parse_args()
    for i, case in enumerate(edits.CASES):
        if args.run and case.agent != args.run:
            continue
        for prepared in (i < 2, i >= 2) if args.run else (True,):
            print(
                json.dumps(
                    trial(
                        args.binary.resolve(strict=True), case, prepared, bool(args.run)
                    )
                ),
                flush=True,
            )
