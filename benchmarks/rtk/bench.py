"""Run the same commands raw, through tokensaver and through rtk.

Each tool gets the command its own `rewrite` produces, which is what its hook
would run. A command a tool does not rewrite runs raw.
"""
import json
import os
import subprocess
import sys

B = os.path.abspath(sys.argv[1])
P = f"{B}/proj"
os.makedirs(f"{B}/out", exist_ok=True)
ENV = dict(
    os.environ,
    HOME=f"{B}/home",
    PATH=f"{B}/bin:" + os.environ["PATH"],
    RTK_TELEMETRY_DISABLED="1",
    GOCACHE=f"{B}/gocache",
    GOMODCACHE=f"{B}/gomod",
    GOFLAGS="-buildvcs=false",
    PYTHONUSERBASE=os.environ["HOME"] + "/.local",
    CARGO_HOME=os.environ.get("CARGO_HOME", os.environ["HOME"] + "/.cargo"),
    RUSTUP_HOME=os.environ.get("RUSTUP_HOME", os.environ["HOME"] + "/.rustup"),
    NO_COLOR="1",
)

# name, directory, command, facts an agent needs in order to act
SCENARIOS = [
    ("go test pass -v", "gopass", "go test -v ./...", []),
    ("go test pass", "gopass", "go test ./...", ["ok"]),
    ("go test fail", "gofail", "go test ./...", ["MARKER_GOASSERT", "TestTotal", "shop_test.go:"]),
    ("go test fail -v", "gofail", "go test -v ./...", ["MARKER_GOASSERT", "TestTotal", "shop_test.go:"]),
    ("go test panic", "gopanic", "go test ./...", ["MARKER_FIRSTFAIL", "assignment to entry in nil map", "a_test.go:9"]),
    ("go test timeout", "gotimeout", "go test -timeout 2s ./...", ["test timed out", "TestHang"]),
    ("go build error", "gobuild", "go build ./...", ["main.go:4", "undefinedThing", "main.go:5"]),
    ("pytest fail", "pyfail", "pytest", ["MARKER_PYASSERT", "test_total", "test_shop.py"]),
    ("pytest fail -v", "pyfail", "pytest -v", ["MARKER_PYASSERT", "test_total", "test_shop.py"]),
    ("pytest collect error", "pycollect", "pytest", ["does_not_exist_marker_mod", "test_c.py"]),
    ("pytest abort", "pycrash", "pytest", ["Abort", "test_crash"]),
    ("cargo build error", "rsbuild", "cargo build --offline", ["E0308", "missing_marker_fn", "src/lib.rs:2", "src/lib.rs:6"]),
    ("cargo test fail", "rstest", "cargo test --offline", ["MARKER_RSASSERT", "total", "src/lib.rs"]),
    ("tsc error", "ts", "tsc --noEmit a.ts", ["TS2322", "markerUndefinedTs", "a.ts"]),
    ("ruff check", "lint", "ruff check a.py", ["marker_undefined_py", "F401", "a.py"]),
    ("make fail", "mk", "make", ["MARKER_MAKEERR"]),
    ("git status", "repo", "git status", ["package-lock.json", "file3.go", "untracked_marker.txt"]),
    ("git log", "repo", "git log", ["change number 0", "change number 29"]),
    ("git log -5", "repo", "git log -5", ["add lockfile", "change number 29"]),
    ("git diff", "repo", "git diff", ["MARKER_DIFFADD", "file3.go", "package-lock.json"]),
    ("git show HEAD~3", "repo", "git show HEAD~3", ["handleRequest27", "change number 27", "Refs: #27"]),
    ("ls -la", "repo", "ls -la", ["untracked_marker.txt", "package-lock.json", "node_modules"]),
    ("tree", "repo", "tree", ["untracked_marker.txt", "file29.go"]),
    ("find", "repo", "find . -name '*.go'", ["file0.go", "file29.go"]),
    ("grep -rn", "repo", "grep -rn handleRequest src", ["file0.go", "file29.go", "MARKER_DIFFADD"]),
    ("cat", "repo", "cat package-lock.json", ['"dep":150']),
    ("docker ps", "repo", "docker ps -a", []),
    ("docker images", "repo", "docker images", []),
    ("pip list", "repo", "pip list", []),
]


def rewrite(tool, cmd, cwd):
    argv = {"tokensaver": ["tokensaver", "rewrite", "--", cmd], "rtk": ["rtk", "rewrite", cmd]}[tool]
    out = subprocess.run(argv, cwd=cwd, env=ENV, capture_output=True, text=True, timeout=30)
    return out.stdout.strip() or cmd


def run(cmd, cwd):
    p = subprocess.run(
        ["bash", "-c", cmd], cwd=cwd, env=ENV, stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT, timeout=300,
    )
    return p.stdout, p.returncode


results = []
only = sys.argv[2:]
for name, d, cmd, facts in SCENARIOS:
    if only and name not in only:
        continue
    cwd = f"{P}/{d}"
    run(cmd, cwd)  # warm build caches so the three runs see the same state
    row = {"name": name, "cmd": cmd}
    for tool in ("raw", "tokensaver", "rtk"):
        actual = cmd if tool == "raw" else rewrite(tool, cmd, cwd)
        out, code = run(actual, cwd)
        text = out.decode("utf-8", "replace")
        with open(f"{B}/out/{name.replace(' ', '_').replace('/', '_')}.{tool}", "w") as f:
            f.write(text)
        row[tool] = {
            "bytes": len(out),
            "exit": code,
            "rewritten": actual != cmd,
            "missing": [x for x in facts if x not in text],
        }
    results.append(row)

print(f"{'scenario':22} {'raw':>7} {'ts':>7} {'rtk':>7}  exit r/t/k   missing facts")
for r in results:
    miss = []
    for t, k in (("raw", "raw"), ("tokensaver", "ts"), ("rtk", "rtk")):
        if r[t]["missing"]:
            miss.append(f"{k}:{r[t]['missing']}")
    flag = lambda t: "" if r[t]["rewritten"] else "*"
    print(
        f"{r['name']:22} {r['raw']['bytes']:7} {r['tokensaver']['bytes']:6}{flag('tokensaver'):1} "
        f"{r['rtk']['bytes']:6}{flag('rtk'):1}  {r['raw']['exit']}/{r['tokensaver']['exit']}/{r['rtk']['exit']}"
        f"        {' '.join(miss)}"
    )
with open(f"{B}/out/results.json", "w") as f:
    json.dump(results, f, indent=1)
