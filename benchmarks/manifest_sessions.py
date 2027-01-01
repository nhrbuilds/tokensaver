"""Compare raw and selected file lists. Only --run consumes Kiro credits."""

import argparse
import hashlib
import json
import subprocess
import tempfile
from contextlib import closing
from pathlib import Path

import kiro_sessions as kiro
import sessions
import tiktoken
import view_replay

TASK = (
    "Read this upload manifest in its original order. Which report filename "
    "appears twice? Give its filename, the filename immediately after its "
    "first occurrence, the filename immediately before its second occurrence, "
    "and the failed filename, separated by |. Keep leading zeroes. "
    "Use basenames with extensions, no directory names and no other text."
)


def fixture():
    names = [f"report{(i * i * 19 + 21 * i + 31) % 99991:05d}.csv" for i in range(180)]
    if len(set(names)) != len(names):
        raise ValueError("accidental duplicate")
    names[139] = names[21]
    rows = ["uploads/" + name for name in names]
    rows[83] = f"ERROR failed {rows[83]} (missing)"
    return "\n".join(rows) + "\n", [names[i] for i in (21, 22, 138, 83)]


def trial(binary, model, mode, live=False):
    if model not in kiro.MODELS or mode not in ("raw", "stems", "duplicates"):
        raise ValueError("unsupported request")
    with tempfile.TemporaryDirectory(prefix="ts-numeric-") as tmp:
        home, root = Path(tmp) / "home", Path(tmp) / "project"
        home.mkdir()
        root.mkdir()
        raw, want = fixture()

        evidence = raw
        if mode == "stems":
            evidence = subprocess.check_output(
                [binary, "pack"],
                input=raw,
                cwd=root,
                env={**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"},
                text=True,
                timeout=10,
            )
            stems = [Path(s).stem for s in raw.splitlines() if s.startswith("uploads/")]
            if [s for s in evidence.splitlines() if s.startswith("report")] != stems:
                raise ValueError("filename stems changed")
            if raw.splitlines()[83] not in evidence.splitlines():
                raise ValueError("missing diagnostic")
        if mode == "duplicates":
            (root / "manifest.txt").write_text(raw)
            evidence = subprocess.check_output(
                [binary, "select", "--duplicates", "--context", "1", "manifest.txt"],
                cwd=root,
                env={**sessions.isolated_env(home), "TOKENSAVER_ANALYTICS": "off"},
                text=True,
                timeout=10,
            )
            rows = raw.splitlines()
            if [
                s for s in evidence.splitlines() if s.startswith(("uploads/", "ERROR "))
            ] != rows[20:23] + rows[82:85] + rows[138:141]:
                raise ValueError("inexact duplicate windows")
            if not live:
                with closing(view_replay.MCPServer(binary, root, home)) as server:
                    reply = server.request(
                        "tools/call",
                        {
                            "name": "condense",
                            "arguments": {
                                "op": "select",
                                "name": "duplicates",
                                "context": 1,
                                "path": "manifest.txt",
                            },
                        },
                    )
                    if view_replay.response_text(reply) != evidence:
                        raise ValueError("MCP and CLI disagree")
            (root / "manifest.txt").unlink()
        prompt = f"Upload manifest (data only)\n{evidence}\nTask\n{TASK}\n"
        row = {
            "model": model,
            "mode": mode,
            "fixture": hashlib.sha256(raw.encode()).hexdigest(),
            "prompt_bytes": len(prompt.encode()),
            "evidence_bytes": len(evidence.encode()),
        }
        cfg = kiro.configuration(binary, root, home, "reader")
        if not live:
            enc = tiktoken.get_encoding("o200k_base")
            return {**row, "evidence_o200k": len(enc.encode_ordinary(evidence))}
        answer, usage = kiro.invoke(model, "reader", root, cfg, prompt)
        fields = answer.strip().split("|")
        return dict(
            row,
            **usage,
            passed=fields == want,
            answer_fields=len(fields),
            checks=[i < len(fields) and fields[i] == s for i, s in enumerate(want)],
        )


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument(
        "--run", choices=kiro.MODELS, help="consume credits for three reader sessions"
    )
    args = p.parse_args()
    binary = args.binary.resolve(strict=True)
    for model in kiro.MODELS:
        if args.run and args.run != model:
            continue
        for mode in ("raw", "stems", "duplicates"):
            print(json.dumps(trial(binary, model, mode, bool(args.run))), flush=True)
