"""Ten captures written before TokenSaver ever saw them.

Run once and record the result. A reducer change made because of a case here
means that case is no longer unseen. Run from the repository root:

    python3 -B benchmarks/holdout_fresh.py > benchmarks/holdout-fresh.json
"""

import json

import holdout
from holdout import near, number


def cases():
    # mypy: many notes, a few errors.
    lines = [
        f'app/views{i}.py:{12 + i}: note: Revealed type is "builtins.int"'
        for i in range(200)
    ]
    lines += [
        'app/pay.py:412: error: Argument 1 to "charge" has incompatible type "str"; expected "int"  [arg-type]',
        'app/pay.py:977: error: "Order" has no attribute "totl"; maybe "total"?  [attr-defined]',
        "Found 2 errors in 1 file (checked 201 source files)",
    ]
    facts = [
        near(1, "app/pay.py:412", 'expected "int"'),
        near(1, "app/pay.py:977", 'maybe "total"'),
        "Found 2 errors in 1 file",
    ]
    yield "types", ["mypy", "app"], 1, lines, facts

    # eslint stylish output across many files.
    lines, facts = [], []
    for i in range(40):
        lines += [
            f"/repo/src/panel{i}.js",
            f"  {7 + i}:5  warning  'tmp{i}' is assigned a value but never used  no-unused-vars",
            "",
        ]
        facts.append(near(2, f"panel{i}.js", f"'tmp{i}'"))
    lines += [
        "/repo/src/cart.js",
        "  91:11  error  'subtotal' is not defined  no-undef",
        "",
        "✖ 41 problems (1 error, 40 warnings)",
    ]
    facts += [
        near(2, "/repo/src/cart.js", "'subtotal' is not defined"),
        "1 error, 40 warnings",
    ]
    yield "lint", ["eslint", "src"], 1, lines, facts

    # Maven compile failure after download noise.
    lines = [
        f"[INFO] Downloading from central: https://repo.example/org/lib{i}/1.0/lib{i}-1.0.pom"
        for i in range(300)
    ]
    lines += [
        "[ERROR] COMPILATION ERROR : ",
        "[ERROR] /repo/src/main/java/shop/Cart.java:[58,21] cannot find symbol",
        "[ERROR]   symbol:   method applyCoupon(int)",
        "[ERROR]   location: class shop.Order",
        "[INFO] BUILD FAILURE",
    ]
    facts = [
        "Cart.java:[58,21] cannot find symbol",
        "applyCoupon(int)",
        "class shop.Order",
        "BUILD FAILURE",
    ]
    yield "build", ["mvn", "compile"], 1, lines, facts

    # npm install with a peer conflict.
    lines = [
        f"npm http fetch GET 200 https://registry.example/dep{i} {20 + i % 30}ms"
        for i in range(300)
    ]
    lines += [
        "npm ERR! code ERESOLVE",
        "npm ERR! ERESOLVE unable to resolve dependency tree",
        'npm ERR! peer react@"^17.0.0" from legacy-widget@3.4.1',
        "npm ERR! Found: react@19.1.0",
    ]
    facts = [
        "ERESOLVE unable to resolve dependency tree",
        'peer react@"^17.0.0" from legacy-widget@3.4.1',
        "Found: react@19.1.0",
    ]
    yield "install", ["npm", "install"], 1, lines, facts

    # pytest collection error.
    lines = [
        "============================= test session starts =============================="
    ]
    lines += [f"platform linux plugin-{i} loaded" for i in range(200)]
    lines += [
        "==================================== ERRORS ====================================",
        "______________________ ERROR collecting tests/test_tax.py ______________________",
        "tests/test_tax.py:3: in <module>",
        "    from shop.tax import rate_for",
        "E   ImportError: cannot import name 'rate_for' from 'shop.tax'",
        "=========================== 1 error in 0.41s ===============================",
    ]
    facts = [
        "tests/test_tax.py:3",
        "cannot import name 'rate_for' from 'shop.tax'",
        "1 error in 0.41s",
    ]
    yield "tests", ["pytest", "-q"], 2, lines, facts

    # nginx access log with a burst of 502s.
    lines, facts = [], []
    for i in range(800):
        code = 502 if i in (222, 223, 224, 610) else 200
        line = f'10.0.{i % 9}.{i % 250} - - [30/Dec/2026:09:{i // 60 % 60:02d}:{i % 60:02d} +0000] "GET /api/items/{i} HTTP/1.1" {code} 512'
        lines.append(line)
        if code == 502:
            facts.append(line)
    yield "logs", ["docker", "logs", "edge"], 0, lines, facts

    # One changed line deep in a generated lock file, plus a source change.
    head = [
        "diff --git a/yarn.lock b/yarn.lock",
        "--- a/yarn.lock",
        "+++ b/yarn.lock",
        "@@ -1,400 +1,400 @@",
    ]
    body = []
    for i in range(200):
        body += [f'-  version "1.0.{i}"', f'+  version "1.1.{i}"']
    source = [
        "diff --git a/src/limit.go b/src/limit.go",
        "--- a/src/limit.go",
        "+++ b/src/limit.go",
        "@@ -40,1 +40,1 @@",
        "-const max = 100",
        "+const max = 1000000",
    ]
    facts = [
        near(400, "a/src/limit.go", "+const max = 1000000"),
        "-const max = 100",
        '"1.1.137"',
        "yarn.lock",
    ]
    yield "diff", ["git", "diff"], 0, head + body + source, facts

    # terraform plan with one destroy among many updates.
    lines = []
    for i in range(80):
        lines += [
            f"  # aws_ssm_parameter.p{i} will be updated in-place",
            f'  ~ resource "aws_ssm_parameter" "p{i}" {{',
            f'      ~ value = "a{i}" -> "b{i}"',
            "    }",
            "",
        ]
    lines += [
        "  # aws_db_instance.ledger must be replaced",
        '-/+ resource "aws_db_instance" "ledger" {',
        '      ~ engine_version = "14" -> "16" # forces replacement',
        "    }",
        "",
        "Plan: 1 to add, 80 to change, 1 to destroy.",
    ]
    facts = [
        "aws_db_instance.ledger must be replaced",
        "forces replacement",
        "1 to destroy",
        '"a79" -> "b79"',
    ]
    yield "plan", ["terraform", "plan"], 0, lines, facts

    # find output where one path differs.
    lines = [f"./vendor/pkg{i}/LICENSE" for i in range(500)]
    lines.insert(317, "./internal/secrets/LICENSE.proprietary")
    facts = [
        "./internal/secrets/LICENSE.proprietary",
        "./vendor/pkg499/LICENSE",
        "./vendor/pkg0/LICENSE",
    ]
    yield "search", ["find", ".", "-name", "LICENSE*"], 0, lines, facts

    # A shell script that fails after progress lines.
    lines = [f"[{i + 1}/250] copying asset_{i}.png" for i in range(250)]
    lines += [
        "deploy.sh: line 88: rsync: command not found",
        "deploy.sh: aborting, 0 of 250 assets published",
    ]
    facts = [
        "line 88: rsync: command not found",
        "0 of 250 assets published",
        number(88),
    ]
    yield "script", ["sh", "deploy.sh"], 127, lines, facts


def built():
    for n, (family, argv, code, lines, facts) in enumerate(cases()):
        raw = "".join(line + "\n" for line in lines)
        yield {
            "name": f"{family}-{n}",
            "family": family,
            "argv": argv,
            "exit": code,
            "raw": raw,
            "facts": facts,
        }


if __name__ == "__main__":
    rows = holdout.evaluate(list(built()))
    print(json.dumps({"totals": holdout.totals(rows), "rows": rows}, indent=1))
