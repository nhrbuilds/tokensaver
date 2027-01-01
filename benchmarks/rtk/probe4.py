"""Feed synthetic container logs to `tokensaver run docker logs` via a fake docker."""
import os
import subprocess
import sys

B = os.path.abspath(sys.argv[1])
d = f"{B}/fake"
os.makedirs(d, exist_ok=True)
with open(f"{d}/docker", "w") as f:
    f.write(f"#!/bin/sh\ncat {d}/log.txt\n")
os.chmod(f"{d}/docker", 0o755)
ENV = dict(os.environ, HOME=f"{B}/home5", PATH=f"{d}:{B}/bin:" + os.environ["PATH"], RTK_TELEMETRY_DISABLED="1")
os.makedirs(f"{B}/home5", exist_ok=True)

noise = [f"2026-01-01 info request {i} served" for i in range(150)]
py = ["Traceback (most recent call last):"]
for i in range(20):
    py += [f'  File "/app/layer{i}.py", line {10 + i}, in call{i}', f"    call{i + 1}()"]
py += ["ValueError: bad input"]
java = ["2026-01-01 ERROR request failed", "java.lang.RuntimeException: wrapper"]
java += [f"\tat com.example.Layer{i}.run(Layer{i}.java:{i + 1})" for i in range(30)]
java += ["Caused by: java.net.ConnectException: Connection refused", "\tat com.example.Db.connect(Db.java:77)"]
rust = ["thread 'main' panicked at src/db.rs:42:9:", "ROOTCAUSE pool exhausted after 30s", "note: run with RUST_BACKTRACE=1"]
plain = ["WARN retrying", "upstream returned status=503 for /pay  ROOTCAUSE503", "giving up"]

CASES = {
    "python 20-frame traceback": (py, ['layer0.py', 'layer12.py', 'layer19.py", line 29', "ValueError: bad input"]),
    "java trace with cause": (java, ["Layer0.java:1", "Layer29.java:30", "Connection refused", "Db.java:77"]),
    "rust panic message line": (rust, ["src/db.rs:42", "ROOTCAUSE pool exhausted"]),
    "failure with no keyword": (plain, ["ROOTCAUSE503"]),
}
for name, (block, facts) in CASES.items():
    with open(f"{d}/log.txt", "w") as f:
        f.write("\n".join(noise[:100] + block + noise[100:]) + "\n")
    for tool, argv in (("tokensaver", ["tokensaver", "run", "docker", "logs", "web"]), ("rtk", ["rtk", "docker", "logs", "web"])):
        out = subprocess.run(argv, env=ENV, capture_output=True, text=True, timeout=30).stdout
        print(f"{name:28} {tool:10} bytes={len(out):6} missing={[x for x in facts if x not in out]}")
