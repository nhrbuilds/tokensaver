"""Measure OpenCode lookups on synthetic fixtures. Provider charges may apply."""

import argparse
import json
import re
import subprocess
import tempfile
from pathlib import Path

from cli_path import DEFAULT_BINARY

CASES = [
    ("build.log", "INFO checking package cart%04d ok", 425,
     "src/cart.go:72:9: error: missing CartID", "\nDONE 1 failed",
     "What is the exact error, source path, line and column?",
     ["src/cart.go", "72", "9", "missing CartID"]),
    ("settings.txt", "worker_%04d = online", 433,
     "invoice_region = cobalt-west-7", "",
     "What is the exact invoice_region value?", ["cobalt-west-7"]),
    ("warnings.log", "WARN dependency %04d deprecated", 511,
     "FATAL src/parser.go:89:3: invalid frame", "",
     "What is the exact FATAL message, path, line and column?",
     ["src/parser.go", "89", "3", "invalid frame"]),
]

METHODS = {
    "builtin": "the built-in read tool",
    "grep": "the built-in grep tool with a relevant pattern",
    "discover": "tokensaver_condense with op read",
    "grep-all": "the built-in grep tool with relevant patterns",
    "batch": ("execute with return await tools.tokensaver.condense("
              "{op:'batch', files:[{path:filename, match:literal}, ...]}) directly. "
              "Choose one relevant literal per file. No discovery needed"),
    "direct": ("execute with return await tools.tokensaver.condense("
               "{op: 'read', path: filename, match: literal}) directly. Choose a relevant "
               "literal for exact lookups. No discovery needed"),
}


def run(root, model, prompt, env=None, *, focus=False, agent=None):
    args = ["opencode", "run", "--standalone", "--archived", "--format", "json", "-m", model]
    agent = agent or ("tokensaver-focus" if focus else None)
    if agent:
        args.extend(["--agent", agent, "--title", "TokenSaver question"])
    else:
        args.append(prompt)
    piped = agent is not None
    result = subprocess.run(
        args, cwd=root, check=False, capture_output=True, text=True, timeout=150, env=env,
        input=prompt if piped else None,
    )
    if "provider.free-limit" in result.stdout or "provider.free-limit" in result.stderr:
        raise RuntimeError("provider.free-limit")
    steps, calls, answer = [], [], []
    for line in result.stdout.splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            raise RuntimeError(f"OpenCode exited {result.returncode} without events") from None
        part = event.get("part", {})
        if event["type"] == "error":
            raise RuntimeError(event.get("error", {}).get("type", "OpenCode error"))
        if event["type"] == "step_finish":
            steps.append(part)
        if event["type"] == "tool_use":
            state = part["state"]
            calls.append([part["tool"], state["status"], state["input"]])
        if event["type"] == "text":
            answer.append(part["text"])
    if result.returncode:
        raise RuntimeError(f"OpenCode exited {result.returncode}")
    if not steps or not answer:
        raise RuntimeError("Incomplete OpenCode response")
    tokens = [step["tokens"] for step in steps]
    return {
        "first_input": tokens[0]["input"] + tokens[0]["cache"]["read"] + tokens[0]["cache"]["write"],
        "input_including_cache": sum(t["input"] + t["cache"]["read"] +
                                     t["cache"]["write"] for t in tokens),
        "input_uncached": sum(t["input"] for t in tokens),
        "output": sum(t["output"] for t in tokens),
        "reasoning": sum(t["reasoning"] for t in tokens),
        "reported_cost": sum(step["cost"] for step in steps),
        "steps": len(steps), "calls": calls, "answer": "\n".join(answer),
    }


def used_method(calls, method, name):
    """Only count completed, attributable reads. Reject mixed routes."""
    reads = 0
    for tool, status, args in calls:
        if status != "completed":
            return False
        if method == "builtin":
            if tool != "read" or Path(args.get("path") or args.get("filePath", "")).name != name:
                return False
        elif method in {"grep", "grep-all"}:
            if tool != "grep" or not args.get("pattern"):
                return False
        elif method == "discover" and tool == "tokensaver_condense":
            if args.get("op") != "read" or Path(args.get("path", "")).name != name:
                return False
        elif method == "discover" and tool in {"tool_search", "search"}:
            continue
        elif tool == "execute":
            code = args.get("code", "")
            op = "batch" if method == "batch" else "read"
            paths = [case[0] for case in CASES] if method == "batch" else [name]
            if (not all(path in code for path in paths) or
                    re.findall(r"tools\.([\w.]+)\s*\(", code) != ["tokensaver.condense"] or
                    not re.search(rf"""\bop["']?\s*:\s*["']{op}["']""", code)):
                return False
        else:
            return False
        reads += 1
    return reads > 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    parser.add_argument("--model", required=True, help="explicit OpenCode provider/model")
    parser.add_argument("--methods", choices=METHODS, nargs="+", default=["builtin", "grep", "direct"])
    parser.add_argument("--run", action="store_true", help="send prompts to the provider")
    args = parser.parse_args()
    if not args.run:
        parser.print_help()
        return
    binary = args.binary.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="tokensaver-eval-") as work:
        for method in dict.fromkeys(args.methods):
            instruction = METHODS[method]
            root = Path(work) / method
            root.mkdir()
            if method in {"batch", "direct", "discover"}:
                server = {"type": "local", "command": [
                    str(binary), "serve", "--root", str(root),
                    "--no-cache", "--inspect"
                ]}
                (root / "opencode.json").write_text(json.dumps({
                    "mcp": {"servers": {"tokensaver": server}}
                }))
            for name, filler, index, target, suffix, _, _ in CASES:
                lines = [target if i == index else filler % i for i in range(900)]
                (root / name).write_text("\n".join(lines) + suffix + "\n")
            tasks = [(case[0], case[-2], case[-1]) for case in CASES]
            if method in {"batch", "grep-all"}:
                tasks = [("build.log, settings.txt and warnings.log",
                          ("Report the build error and FATAL message with source paths, lines "
                          "and columns, plus the invoice_region value."),
                          [value for case in CASES for value in case[-1]])]
            for name, question, expected in tasks:
                prompt = (f"Read {name}. {question} Use only {instruction}. Answer "
                          "in one short line from the evidence, UNKNOWN if absent. No changes.")
                try:
                    row = run(root, args.model, prompt)
                except (RuntimeError, subprocess.TimeoutExpired) as err:
                    print(json.dumps({"method": method, "file": name, "model": args.model,
                                          "error": str(err)[:320]}), flush=True)
                    continue
                row.update(method=method, file=name, model=args.model,
                           route_matches=used_method(row["calls"], method, name),
                           contains_expected=all(re.search(r"(?<!\w)" + re.escape(s) + r"(?!\w)", row["answer"])
                                                 for s in expected))
                print(json.dumps(row), flush=True)


if __name__ == "__main__":
    main()
