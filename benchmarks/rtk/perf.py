"""Latency, memory and rewrite coverage for tokensaver and rtk."""
import json
import os
import statistics
import subprocess
import sys
import time

B = os.path.abspath(sys.argv[1])
ENV = dict(os.environ, HOME=f"{B}/home3", PATH=f"{B}/bin:" + os.environ["PATH"], RTK_TELEMETRY_DISABLED="1")
os.makedirs(f"{B}/home3", exist_ok=True)
REPO = f"{B}/proj/repo"


def median_ms(argv, n=60, stdin=None):
    times = []
    for _ in range(n):
        t = time.perf_counter()
        subprocess.run(argv, cwd=REPO, env=ENV, input=stdin, capture_output=True)
        times.append((time.perf_counter() - t) * 1000)
    times.sort()
    return statistics.median(times), times[int(n * 0.95)]


print("latency, ms (median / p95 of 60)")
for label, argv in [("git status raw", ["git", "status"]), ("tokensaver run git status", ["tokensaver", "run", "git", "status"]),
                    ("rtk git status", ["rtk", "git", "status"]), ("git log raw", ["git", "log"]),
                    ("tokensaver run git log", ["tokensaver", "run", "git", "log"]), ("rtk git log", ["rtk", "git", "log"])]:
    m, p = median_ms(argv)
    print(f"  {label:28} {m:6.1f} / {p:6.1f}")
payload = json.dumps({"tool_name": "Bash", "tool_input": {"command": "git status"}}).encode()
for tool in ("tokensaver", "rtk"):
    m, p = median_ms([tool, "hook", "claude"], stdin=payload)
    print(f"  {tool + ' hook claude':28} {m:6.1f} / {p:6.1f}")

print("\npeak RSS, MB, reducing an 8 MB log")
big = "seq 1 1000000"
for label, argv in [("raw", ["sh", "-c", big]), ("tokensaver", ["tokensaver", "run", "sh", "-c", big]),
                    ("rtk proxy", ["rtk", "proxy", "sh", "-c", big])]:
    code = ("import resource,subprocess,sys;subprocess.run(sys.argv[1:],stdout=subprocess.DEVNULL if False else subprocess.PIPE);"
            "print(resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss//1024)")
    out = subprocess.run(["python3", "-c", code, *argv], env=ENV, cwd=REPO, capture_output=True, text=True)
    print(f"  {label:12} {out.stdout.strip()}")

COMMANDS = """git status|git log|git diff|git show|git add .|git commit -m x|git push|git pull|git fetch|git branch -a|git stash list
ls -la|tree|find . -name x|grep -rn x .|rg x|cat a.txt|head -50 a.txt|tail -100 a.log|wc -l a.txt|diff a b
go test ./...|go build ./...|go vet ./...|golangci-lint run|cargo build|cargo test|cargo clippy|pytest|python -m pytest
ruff check .|mypy .|pip list|pip install x|uv sync|npm test|npm run build|npm install|npm ls|npm audit|pnpm test|yarn test
npx tsc --noEmit|npx eslint .|npx prettier --check .|npx vitest run|npx jest|npx playwright test|next build
docker ps|docker images|docker logs web|docker compose ps|docker build .|kubectl get pods|kubectl logs p|kubectl describe pod p
gh pr list|gh pr view 1|gh run list|curl http://x|wget http://x|aws s3 ls|terraform plan|make|mvn test|gradle test|dotnet test
env|ps aux|df -h|du -sh .|journalctl -u x|systemctl status x|psql -c 'select 1'|git diff 2>&1|go test ./... 2>&1 | tail -30|cd src && make"""
names = [c for line in COMMANDS.splitlines() for c in line.split("|") if c]
# The one pipeline above contains a pipe, so re-join it.
if "go test ./... 2>&1 " in names:
    i = names.index("go test ./... 2>&1 ")
    names[i:i + 2] = ["go test ./... 2>&1 | tail -30"]


def rewrites(tool, cmd):
    argv = {"tokensaver": ["tokensaver", "rewrite", "--", cmd], "rtk": ["rtk", "rewrite", cmd]}[tool]
    e = dict(ENV, TOKENSAVER_HOOK_MUTATING="on")
    out = subprocess.run(argv, cwd=REPO, env=e, capture_output=True, text=True).stdout.strip()
    return bool(out) and out != cmd


ts = {c for c in names if rewrites("tokensaver", c)}
rk = {c for c in names if rewrites("rtk", c)}
print(f"\nrewrite coverage over {len(names)} common commands: tokensaver {len(ts)}, rtk {len(rk)}")
print("  only rtk:       ", ", ".join(c for c in names if c in rk - ts))
print("  only tokensaver:", ", ".join(c for c in names if c in ts - rk))
print("  neither:        ", ", ".join(c for c in names if c not in ts | rk))
