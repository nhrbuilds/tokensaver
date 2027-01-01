"""Paired navigation from a single function name. Default runs no models.

Generated modules are executable checks on the expected results. The questions
give no file list, helper names or instructions to use a particular tool.
"""

import argparse
import json
import os
import subprocess
import sysconfig
import tempfile
from pathlib import Path
from typing import NamedTuple

from cli_path import DEFAULT_BINARY
import edits
import repairs
import sessions


class Case(NamedTuple):
    name: str
    client: str
    first: bool
    entry: str
    task: str
    outputs: str
    helpers: str
    sources: dict
    runner: tuple


CASES = (
    Case(
        "orders",
        "codex",
        True,
        "orderState",
        "For orderState with arguments (2,2,False), (4,2,True) and (0,0,False), "
        "what strings are returned in order? Then name the functions that gate partial shipments and check stock sufficiency respectively.",
        "ready split empty",
        "allowSplit hasStock",
        {
            "orders.py": """from decision import chooseState

def orderState(requested, available, premium):
    if requested < 1:
        return "empty"
    return chooseState(requested, available, premium)
""",
            "decision.py": """from policy import allowSplit
from store import hasStock

def chooseState(count, available, priority):
    if hasStock(count, available):
        return "ready"
    if allowSplit(priority, available):
        return "split"
    return "waiting"
""",
            "store.py": """def hasStock(count, available):
    return available >= count
""",
            "policy.py": """from limits import reserve

def allowSplit(priority, available):
    return available > reserve(priority)
""",
            "limits.py": """def reserve(priority):
    return 1 if priority else 3
""",
        },
        (
            "python3",
            "-B",
            "-c",
            "from orders import orderState; print(orderState(2,2,False),orderState(4,2,True),orderState(0,0,False))",
        ),
    ),
    Case(
        "redirects",
        "claude",
        False,
        "resolveRoute",
        'For resolveRoute called with ("/Go/",false), ("/GO",true) and ("/",false), '
        "give the exact return strings in order, then the function names that normalize the input and choose the signed-in destination respectively.",
        "/login /board /home",
        "cleanPath accountPath",
        {
            "router.js": """const { cleanPath } = require("./normalize");
const { dispatch } = require("./paths");

function resolveRoute(url, signedIn) {
  return dispatch(cleanPath(url), signedIn);
}
module.exports = resolveRoute;
""",
            "normalize.js": """const { trimSlash } = require("./slash");

function cleanPath(url) {
  return trimSlash(url.toLowerCase());
}
module.exports = { cleanPath };
""",
            "slash.js": """function trimSlash(value) {
  return value.endsWith("/") ? value.slice(0, -1) : value;
}
module.exports = { trimSlash };
""",
            "paths.js": """const { accountPath } = require("./account");

function dispatch(path, signedIn) {
  if (!path) return "/home";
  return path === "/go" ? accountPath(signedIn) : "/missing";
}
module.exports = { dispatch };
""",
            "account.js": """function accountPath(signedIn) {
  return signedIn ? "/board" : "/login";
}
module.exports = { accountPath };
""",
        },
        (
            "node",
            "-e",
            'const f=require("./router"); console.log(f("/Go/",false),f("/GO",true),f("/",false))',
        ),
    ),
    Case(
        "retries",
        "opencode",
        False,
        "retryStatus",
        "For retryStatus with (429,0), (503,3) and (408,5), give the exact strings returned in order. "
        "Then give the functions that choose the attempt limit and determine whether a status is retryable respectively.",
        "slow stop stop",
        "attemptLimit canRetry",
        {
            "requests.php": """<?php
require_once __DIR__ . '/retry.php';
function retryStatus(int $code, int $attempt): string {
    return retryDecision($code, max(0, $attempt));
}
""",
            "retry.php": """<?php
require_once __DIR__ . '/codes.php';
require_once __DIR__ . '/thresholds.php';
require_once __DIR__ . '/timing.php';
function retryDecision(int $code, int $attempt): string {
    if (!canRetry($code) || $attempt >= attemptLimit($code)) return 'stop';
    return delayKind($code);
}
""",
            "codes.php": """<?php
function canRetry(int $code): bool {
    return $code === 429 || $code >= 500;
}
""",
            "thresholds.php": """<?php
function attemptLimit(int $code): int {
    return $code === 429 ? 5 : 3;
}
""",
            "timing.php": """<?php
function delayKind(int $code): string {
    return $code === 429 ? 'slow' : 'fast';
}
""",
        },
        (
            "php",
            "-n",
            "-r",
            "require 'requests.php'; echo retryStatus(429,0).' '.retryStatus(503,3).' '.retryStatus(408,5);",
        ),
    ),
    Case(
        "storage",
        "opencode",
        True,
        "StorageTier",
        "For StorageTier called with (1, false), (1025, false) and (0, true), give the strings returned in order. "
        "Then name the functions that round bytes to whole blocks and set the free block allowance respectively.",
        "basic pro idle",
        "roundedBlocks freeLimit",
        {
            "store.go": """package main

func StorageTier(size int, member bool) string {
    return pickTier(roundedBlocks(size), member)
}
""",
            "blocks.go": """package main

func roundedBlocks(size int) int {
    return (size + 1023) / 1024
}
""",
            "tier.go": """package main

func pickTier(blocks int, member bool) string {
    if blocks == 0 { return "idle" }
    if blocks <= freeLimit(member) { return "basic" }
    return "pro"
}
""",
            "plan.go": """package main

func freeLimit(member bool) int {
    if member { return bonusLimit() }
    return 1
}
""",
            "member.go": """package main

func bonusLimit() int { return 4 }
""",
        },
        ("go", "run", "."),
    ),
)


def library_cases():
    src = Path(sysconfig.get_path("stdlib"))
    go = (
        Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
        / "src"
        / "path"
        / "filepath"
    )
    return (
        Case(
            "patterns",
            "codex",
            False,
            "Match",
            'Trace `Match` and its helpers on Linux. Give lowercase match booleans for ("a*", "a/b"), ("?","é"), ("[a-c]","d"), then name the function that splits the pattern into chunks and the one that decodes an escaped character in a class.',
            "false true false",
            "scanChunk getEsc",
            {
                p.name: p.read_text()
                for p in sorted(go.glob("*.go"))
                if not p.name.endswith("_test.go")
            },
            ("go", "run", "probe.go"),
        ),
        Case(
            "ranges",
            "claude",
            True,
            "unified_diff",
            "Trace unified_diff and its helper functions. Give the exact ed range text, without signs, for zero-based start and exclusive stop pairs (3,3), (3,4), (3,6), then name the range formatter and the argument type checker.",
            "3,0 4 4,3",
            "_format_range_unified _check_types",
            {"difflib.py": (src / "difflib.py").read_text()},
            (
                "python3",
                "-I",
                "-c",
                "import difflib as d;print(*(d._format_range_unified(3,x) for x in (3,4,6)))",
            ),
        ),
        Case(
            "brackets",
            "opencode",
            False,
            "urlsplit",
            "Trace `urlsplit` and its helpers. For each of http://[127.0.0.1]/, http://[v1.example]/ and http://[::1]x/ give OK or the exception class raised during splitting. Then name the helper that checks bracket placement and the helper that validates the bracketed host.",
            "ValueError OK ValueError",
            "_check_bracketed_netloc _check_bracketed_host",
            {"parse.py": (src / "urllib" / "parse.py").read_text()},
            (
                "python3",
                "-I",
                "-c",
                """from urllib.parse import urlsplit
result = []
for host in ('[127.0.0.1]', '[v1.example]', '[::1]x'):
    try:
        urlsplit('http://' + host + '/')
        result.append('OK')
    except ValueError:
        result.append('ValueError')
print(*result)
""",
            ),
        ),
    )


def verify(case, root):
    if case.name == "patterns":
        (root / "probe.go").write_text("""package main
import ("fmt"; "path/filepath")
func main(){
    a,_:=filepath.Match("a*", "a/b")
    b,_:=filepath.Match("?", "é")
    c,_:=filepath.Match("[a-c]", "d")
    fmt.Println(a,b,c)
}
""")
    elif case.name == "storage":
        (root / "go.mod").write_text("module fixture\n\ngo 1.26\n")
        (root / "probe.go").write_text(
            'package main\nimport "fmt"\nfunc main(){fmt.Println(StorageTier(1,false),StorageTier(1025,false),StorageTier(0,true))}\n'
        )
    result = subprocess.check_output(
        case.runner,
        text=True,
        cwd=root,
        timeout=120,
        env={**os.environ, "GOPROXY": "off", "GOWORK": "off", "GOFLAGS": ""},
    )
    if result.strip() != case.outputs:
        raise ValueError(f"bad reference for {case.name}")


def trial(binary, case, enabled, live, automatic=False, *, client_call=None):
    task = (
        case.task
        + " Return only these five values separated by one space, without labels. Read project files only. No edits or network."
    )
    with tempfile.TemporaryDirectory(prefix="ts-related-") as d:
        root, home, check = [
            Path(d) / name for name in ("project", "home", "reference")
        ]
        home.mkdir()
        for path in (root, check):
            path.mkdir()
            for name, body in case.sources.items():
                (path / name).write_text(body)
        verify(case, check)
        prompt = task
        if enabled:
            flags = (
                ["--auto", "--agent", case.client]
                if automatic
                else ["--related", case.entry]
            )
            prompt = subprocess.check_output(
                [str(binary), "brief", *flags, "--task", task],
                cwd=root,
                text=True,
                env=sessions.isolated_env(home),
                timeout=20,
            )
            if not prompt.endswith("\nTask\n" + task + "\n") or any(
                name not in prompt
                for name in (case.helpers.split() if automatic else case.sources)
            ):
                raise ValueError(f"incomplete evidence in {case.name}")
        row = {
            "case": case.name,
            "agent": case.client,
            "model": repairs.MODELS[case.client],
            "enabled": enabled,
            "fixture": repairs.digest(root),
            "prompt_bytes": len(prompt.encode()),
        }
        if not live:
            return row
        if case.client == "opencode":
            usage = edits.invoke_free(root, home, prompt, True)
        else:
            row["effort"] = "medium" if case.client == "codex" else "low"
            usage = (client_call or repairs.invoke)(
                case.client,
                root,
                home,
                None,
                prompt,
                False,
                pipe=True,
                effort=row["effort"],
            )
        answer = sessions.clean_answer(usage.pop("answer"))
        row.update(usage)
        row["passed"] = answer == case.outputs + " " + case.helpers
        if repairs.digest(root) != row["fixture"]:
            raise ValueError("project modified")
        return row


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary", type=Path, default=DEFAULT_BINARY)
    p.add_argument(
        "--stdlib",
        action="store_true",
        help="use --auto with three local Go and Python library questions",
    )
    p.add_argument(
        "--named",
        action="store_true",
        help="name the source file in both --stdlib arms",
    )
    p.add_argument("--case", action="append")
    p.add_argument(
        "--run", action="store_true", help="run both arms, up to eight CLI sessions"
    )
    p.add_argument(
        "--prepared-only",
        action="store_true",
        help="repeat only prepared prompts against previous controls",
    )
    args = p.parse_args()
    if args.prepared_only and not args.run:
        p.error("--prepared-only requires --run")
    checked = False
    cases = library_cases() if args.stdlib else CASES
    if args.named:
        if not args.stdlib:
            p.error("--named requires --stdlib")
        paths = {"patterns": "match.go", "ranges": "difflib.py", "brackets": "parse.py"}
        cases = tuple(
            case._replace(task=f"In {paths[case.name]}, {case.task}") for case in cases
        )
    if args.case and set(args.case) - {c.name for c in cases}:
        p.error("choose cases from " + ", ".join(c.name for c in cases))
    for case in cases:
        if args.case and case.name not in args.case:
            continue
        if case.client == "opencode" and args.run and not checked:
            edits.check_catalog()
            checked = True
        for enabled in (
            (case.first, not case.first)
            if args.run and not args.prepared_only
            else (True,)
        ):
            print(
                json.dumps(
                    trial(args.binary.resolve(), case, enabled, args.run, args.stdlib)
                ),
                flush=True,
            )


if __name__ == "__main__":
    main()
