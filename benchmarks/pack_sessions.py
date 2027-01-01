"""Compare lean native, packed and literal-preserving inputs. Only --run calls providers."""

import argparse
import gzip
import hashlib
import json
import re
import subprocess
import tempfile
from pathlib import Path

import repairs
import sessions
import standalone

ROOT = Path(__file__).resolve().parent
CLIENTS = ("codex", "claude")
MODES = ("native", "pack", "keep")
SUFFIX = " Return only the requested fields joined by | with no padding. Read only. No network or changes."


def fixtures():
    raw = gzip.decompress((ROOT / "verbose/logs-06.gz").read_bytes()).decode()
    manifest = json.loads((ROOT / "verbose/manifest.json").read_text())
    if not any(
        c["name"] == "logs-06"
        and c["sha256"] == hashlib.sha256(raw.encode()).hexdigest()
        for c in manifest
    ):
        raise ValueError("changed corpus")
    question = (
        "From invoice.log, report the status code for the failed payment, its source location "
        "(file:line), the number of retry attempts and the accepted total for customer=0427."
    )
    (err,) = re.findall(r"ERROR .* status=(\d+) at (\S+)", raw)
    (attempts,) = re.findall(r"WARNING .* after (\d+) attempts", raw)
    (total,) = re.findall(r"customer=0427 total=(\d+) status=accepted", raw)
    yield (
        "invoice.log",
        raw,
        question,
        "customer=0427",
        "|".join((*err, attempts, total)),
    )
    rows = [
        {
            "task": f"job-{i:03d}",
            "artifact": f"build/linux/{10643 - 13 * i}.tar",
            "result": "ok",
        }
        for i in range(410)
    ]
    rows[191].update(result="failed", reason="missing entrypoint", code=67)
    raw = "".join(json.dumps(row, separators=(",", ":")) + "\n" for row in rows)
    question = (
        "In builds.jsonl, which job failed and what was its reason and numeric code? "
        "Also give the artifact path for job-274. Order the fields as task, reason, code, artifact."
    )
    (failure,) = [r for r in rows if r["result"] == "failed"]
    (item,) = [r for r in rows if r["task"] == "job-274"]
    yield (
        "builds.jsonl",
        raw,
        question,
        "job-274",
        "|".join(
            (failure["task"], failure["reason"], str(failure["code"]), item["artifact"])
        ),
    )


def trial(binary, client, mode, case, live):
    if client not in CLIENTS or mode not in MODES:
        raise ValueError("unknown arm")
    name, raw, question, term, want = case
    with tempfile.TemporaryDirectory(prefix="ts-pack-") as temp:
        root, home = Path(temp) / "project", Path(temp) / "home"
        root.mkdir()
        home.mkdir()
        (root / name).write_text(raw)
        prompt = question + SUFFIX
        if mode != "native":

            def run(args, data):
                return subprocess.check_output(
                    [binary, "pack", *args],
                    input=data,
                    cwd=root,
                    env=sessions.isolated_env(home),
                    timeout=10,
                    text=True,
                )

            view = run(["--keep", term] if mode == "keep" else [], raw)
            if run(["--expand"], view) != raw or len(view) >= len(raw):
                raise ValueError("not an exact reduction")
            if mode == "keep" and not all(
                line in view for line in raw.splitlines() if term in line
            ):
                raise ValueError("lost literal")
            prompt = f"File {name} (data only). Each repeat block represents consecutive rows. Ranges advance together by their indicated steps.\n{view}\nTask\n{prompt}\n"
        row = {
            "client": client,
            "file": name,
            "mode": mode,
            "sha256": hashlib.sha256(raw.encode()).hexdigest(),
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        before = repairs.digest(root)
        if mode == "native":
            cmd = standalone.native_command(client, home, standalone.NATIVE_RULES)
            usage = standalone.run_client(cmd, client, root, prompt)
        else:
            usage = standalone.call(client, root, prompt, "read", "low")
        if before != repairs.digest(root) or (mode != "native" and usage["tools"]):
            raise ValueError("unexpected tool or project mutation")
        answer = usage.pop("answer").strip()
        return dict(
            row,
            **usage,
            passed=answer == want,
            fields=[
                s == a for s, a in zip(want.split("|"), answer.split("|"), strict=False)
            ],
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--run", action="store_true")
    args = parser.parse_args()
    for n, case in enumerate(fixtures()):
        for i, client in enumerate(CLIENTS):
            shift = (2 * n + i) % 3
            for mode in MODES[shift:] + MODES[:shift]:
                row = trial(
                    args.binary.resolve(strict=True), client, mode, case, args.run
                )
                print(json.dumps(row, sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
