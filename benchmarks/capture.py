"""Generate a new, versioned verbose corpus. Never overwrite the frozen release corpus."""

import argparse
import gzip
import hashlib
import io
import json
import logging
import os
import subprocess
import tempfile
from pathlib import Path


def command(args, root, expected=0):
    env = dict(
        os.environ,
        LC_ALL="C",
        NO_COLOR="1",
        PYTEST_DISABLE_PLUGIN_AUTOLOAD="1",
        GIT_CONFIG_GLOBAL=os.devnull,
        GIT_CONFIG_NOSYSTEM="1",
        GOWORK="off",
    )
    result = subprocess.run(
        args,
        cwd=root,
        check=False,
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        timeout=90,
    )
    if result.returncode != expected:
        raise ValueError(args, result.returncode, result.stdout[:300])
    return result.stdout.replace(str(root).encode(), b"/project")


def compiler(d, i):
    n = 310 + i * 9
    if i % 3 == 0:
        args = ["tsc", "--noEmit", "--skipLibCheck", "--pretty", "false", "app.ts"]
        lines = [f"const val{k:04}: number = 'abc';" for k in range(n)]
        lines[n // 2] = "const rate = missingRate;"
        (d / "app.ts").write_text("\n".join(lines))
        return args, 2, command(args, d, 2)
    compiler_name = "gcc" if i % 3 == 1 else "g++"
    path = "calc.c" if compiler_name == "gcc" else "calc.cpp"
    args = [compiler_name, "-fsyntax-only", "-fdiagnostics-color=never", path]
    lines = [
        "#error missing_config" if i not in (5, 10) else f"#error missing_option_{k}"
        for k in range(n)
    ]
    lines[n // 3] = "#error missing_rate"
    (d / path).write_text("\n".join(lines))
    return args, 1, command(args, d, 1)


def tests(d, i):
    n = 410 + i * 10
    if i % 3 == 0:
        (d / "go.mod").write_text("module shop\n\ngo 1.24\n")
        (d / "cart_test.go").write_text(
            'package shop\nimport ("testing"; "strconv")\nfunc TestCart(t *testing.T){\n'
            f" for i:=0;i<{n};i++ "
            '{t.Run("item"+strconv.Itoa(i),func(t *testing.T){'
            f"if i=={n // 2} "
            '{ t.Errorf("got 89 want 45") }})}}\n'
        )
        return (
            ["go", "test", "-v", "."],
            1,
            command(["go", "test", "-json", "-v", "."], d, 1),
        )
    if i % 3 == 1:
        args = ["pytest", "-v", "test_cart.py"]
        code = [
            "import pytest",
            f"@pytest.mark.parametrize('item',range({n}))",
            "def test_invoice(item):",
            f"    assert item != {n // 2}",
        ]
    else:
        args = ["python3", "-m", "unittest", "-v"]
        code = ["import unittest", "class Cart(unittest.TestCase):"] + [
            f"    def test_cart_{k:04}(self): self.assertEqual({k}, {k + int(k == n // 2)})"
            for k in range(n)
        ]
    (d / "test_cart.py").write_text("\n".join(code) + "\n")
    return args, 1, command(args, d, 1)


def logs(d, i):
    # Local application output replayed through the Docker logs path.
    buf = io.StringIO()
    log = logging.getLogger("invoice")
    log.setLevel(logging.INFO)
    log.propagate = False
    handler = logging.StreamHandler(buf)
    handler.setFormatter(logging.Formatter("%(levelname)s %(name)s %(message)s"))
    log.addHandler(handler)
    for k in range(620 + i * 8):
        if k == 310:
            log.error("payment failed order=%d status=503 at checkout.py:27", i)
            log.warning("retry exhausted after 5 attempts")
        elif i in (6, 11):
            log.info("customer=%04d total=%d status=accepted", k, k * 17)
        elif i % 3 == 0:
            log.info("heartbeat status=200 worker=%d", i)
        elif i % 3 == 1:
            log.info(
                "phase=%s queue drained status=200", ("build", "test", "deploy")[k % 3]
            )
        else:
            log.info("worker ready iteration=%d status=200", k)
    log.removeHandler(handler)
    return ["docker", "logs", "invoice"], 0, buf.getvalue().encode()


def diff(d, i):
    command(["git", "init", "-q"], d)
    path = d / (
        "labels.py"
        if i in (3, 7, 10)
        else "assets.min.js"
        if i % 2
        else "package-lock.json"
    )
    source = d / "fee.py"
    for revision in (1, 2):
        source.write_text(f"def fee(n):\n    return n + {revision}\n")
        n = 440 + i * 11
        if path.suffix == ".json":
            data = {
                "packages": {
                    f"node_modules/item{k}": {"version": f"1.{revision}.{k}"}
                    for k in range(n)
                }
            }
            path.write_text(json.dumps(data, indent=2) + "\n")
        elif path.suffix == ".js":
            path.write_text(
                "".join(f"var n{k}={k + revision};" for k in range(n)) + "\n"
            )
        else:
            path.write_text(
                "".join(f"label{k} = 'billing_{revision}_{k}'\n" for k in range(n))
            )
        if revision == 1:
            command(["git", "add", "."], d)
    return ["git", "diff"], 0, command(["git", "diff", "--no-color"], d)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("destination", type=Path)
    out = p.parse_args().destination
    out.mkdir()
    manifest = []
    for family in (compiler, tests, logs, diff):
        for i in range(12):
            with tempfile.TemporaryDirectory() as tmp:
                argv, code, raw = family(Path(tmp), i)
            name = f"{family.__name__}-{i:02}"
            (out / (name + ".gz")).write_bytes(gzip.compress(raw, mtime=0))
            manifest.append(
                {
                    "name": name,
                    "split": "development" if i in (0, 1, 2, 3) else "validation",
                    "argv": argv,
                    "exit": code,
                    "sha256": hashlib.sha256(raw).hexdigest(),
                }
            )
            print(name, len(raw), flush=True)
    (out / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")


if __name__ == "__main__":
    main()
