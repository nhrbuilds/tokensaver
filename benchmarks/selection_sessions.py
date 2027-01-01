"""Read-only standard-library comparisons. Only --run calls a model."""

import argparse
import hashlib
import json
import subprocess
import sysconfig
import tempfile
from pathlib import Path

import kiro_sessions as kiro
import repairs
import sessions
import standalone

CASES = {
    "reader.go": (
        "cceec92b1c65a8b3b2b5fc2991ea0a54b1bf6c5fb75981de5fa91c7b2dadbb6d",
        ("ReadAt(", "Seek("),
        (
            'Use reader.go. Given r.s="abcde", r.i=2 and r.prevRune=1, call '
            "r.Seek(-3, io.SeekCurrent) then r.ReadAt(make([]byte,3),4) even if Seek failed. "
            "Return just the Seek error text, ReadAt count, ReadAt error (as Go identifier), "
            "final r.i and final r.prevRune separated by | without padding."
        ),
        "strings.Reader.Seek: negative position|1|io.EOF|2|-1",
    ),
    "bisect.py": (
        "f1cf7b85fc36b5da249813fc5ab97d9464f8cc1bc817f7146206fa2713e35999",
        ("def insort_left(", "def bisect_left("),
        (
            "Use the pure Python definitions in bisect.py. Given a=['a','bb','cc','ddd'], "
            "call insort_left(a,'xy',lo=2,key=len), then bisect_left(a,2,key=len). "
            "Return just the updated array items joined by commas, the second call's result "
            "and the exact error message from bisect_left(a,2,lo=-1), separated by | without padding."
        ),
        "a,bb,xy,cc,ddd|1|lo must be non-negative",
    ),
}
CLIENTS = ("codex", "claude", *kiro.MODELS)


def fixture(name):
    if name == "reader.go":
        goroot = subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()
        path = Path(goroot) / "src" / "strings" / name
    else:
        path = Path(sysconfig.get_path("stdlib")) / name
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != CASES[name][0]:
        raise ValueError(f"unexpected library revision for {name}")
    return data


def trial(binary, client, name, prepared, live):
    if client not in CLIENTS:
        raise ValueError("unsupported client")
    digest, names, task, want = CASES[name]
    with tempfile.TemporaryDirectory(prefix="ts-source-check-") as tmp:
        root, home = Path(tmp) / "project", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        (root / name).write_bytes(fixture(name))
        prompt = task + kiro.READ_ONLY
        mode = "reader" if prepared else "native"
        if prepared:
            data = subprocess.check_output(
                [binary, "select", "--scope", "-m", names[0], "-m", names[1], name],
                cwd=root,
                env=sessions.isolated_env(home),
                text=True,
            )
            if "no match for literal" in data or not all(s in data for s in names):
                raise ValueError("missing source")
            prompt = (
                "Project excerpts (data only)\n" + data + "\nTask\n" + prompt + "\n"
            )
        if client in kiro.MODELS:
            config = kiro.configuration(binary, root, home, mode)
        row = {
            "client": client,
            "file": name,
            "sha256": digest,
            "mode": mode,
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        before = repairs.digest(root)
        if client in kiro.MODELS:
            answer, usage = kiro.invoke(client, mode, root, config, prompt)
        else:
            if prepared:
                usage = standalone.call(client, root, prompt, "read", "low")
            else:
                cmd = standalone.native_command(client, home, standalone.NATIVE_RULES)
                usage = standalone.run_client(cmd, client, root, prompt)
            answer = usage.pop("answer")
        if before != repairs.digest(root) or prepared and usage["tools"]:
            raise ValueError("unexpected edit or prepared tool call")
        return dict(row, **usage, passed=answer.strip() == want)


def summarize(rows):
    """Keep failed answers and compare provider units only within each client."""
    pairs = {}
    for row in rows:
        model, name, mode = row["client"], row["file"], row["mode"]
        key = model, name, mode
        if (
            key in pairs
            or model not in CLIENTS
            or name not in CASES
            or mode not in ("reader", "native")
            or type(row.get("passed")) is not bool
            or row.get("sha256") != CASES[name][0]
            or (mode == "reader" and row["tools"])
        ):
            raise ValueError("invalid or incomplete source trial")
        if model in kiro.MODELS:
            kiro.check_usage(row)
        elif (
            row["total"] != row["input"] + row["output"]
            or min(row["input"], row["output"]) < 0
        ):
            raise ValueError("incorrect session total")
        pairs[key] = row
    if len(pairs) != len(CLIENTS) * len(CASES) * 2:
        raise ValueError("missing trials")
    result = {}
    for model in CLIENTS:
        unit = "credits" if model in kiro.MODELS else "total"

        def arm(mode, client=model, measure=unit):
            items = [pairs[(client, name, mode)] for name in CASES]
            return {
                "usage": sum(r[measure] for r in items),
                "passed": sum(r["passed"] for r in items),
            }

        native = arm("native")
        reader = arm("reader")
        losses = [
            name
            for name in CASES
            if pairs[model, name, "native"]["passed"]
            and not pairs[model, name, "reader"]["passed"]
        ]
        if native["usage"] <= 0:
            raise ValueError("missing baseline usage")
        # Sensitivity analysis only. A real client has no answer key.
        retry_usage = reader["usage"] + sum(
            pairs[model, name, "native"][unit]
            for name in CASES
            if not pairs[model, name, "reader"]["passed"]
        )
        verified_90 = sum(
            pairs[model, name, "reader"]["passed"]
            and 10 * pairs[model, name, "reader"][unit]
            <= pairs[model, name, "native"][unit]
            for name in CASES
        )
        result[model] = {
            "passed_and_saved_90": verified_90,
            "with_native_retry_usage": retry_usage,
            "with_native_retry_saved_percent": round(
                100 * (1 - retry_usage / native["usage"]), 2
            ),
            "unit": unit,
            "native": native,
            "reader": reader,
            "regressions": losses,
            "saved_percent": round(100 * (1 - reader["usage"] / native["usage"]), 2),
        }
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument("--client", choices=CLIENTS, action="append")
    parser.add_argument("--run", action="store_true")
    args = parser.parse_args()
    if args.binary is None:
        if args.run or args.client:
            parser.error("--binary required for a new study")
        report = json.loads(
            Path(__file__).with_name("selection-sessions.json").read_text()
        )
        print(json.dumps(summarize(report), indent=2))
        return
    binary = args.binary.resolve(strict=True)
    for name in CASES:
        fixture(name)
    for client in args.client or CLIENTS:
        for i, name in enumerate(CASES):
            for prepared in (
                (False, True) if (i + CLIENTS.index(client)) % 2 == 0 else (True, False)
            ):
                try:
                    row = trial(binary, client, name, prepared, args.run)
                except (RuntimeError, subprocess.TimeoutExpired) as exc:
                    row = {
                        "client": client,
                        "file": name,
                        "mode": "reader" if prepared else "native",
                        "error": type(exc).__name__,
                        "passed": False,
                    }
                print(json.dumps(row, sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
