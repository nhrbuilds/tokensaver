"""Fresh captures that no reducer was tuned on.

Each case states the facts an agent needs before TokenSaver sees the text.
The captures are generated here, so no file or recorded output is borrowed.
Run from the repository root:

    python3 -B benchmarks/holdout.py > benchmarks/holdout.json
"""

import hashlib
import json
import os
import re
import subprocess
from pathlib import Path

import measure

ROOT = Path(__file__).resolve().parents[1]


def number(n):
    """A fact that a line or column number is still visible."""
    return ("number", str(n))


def near(window, anchor, fact):
    """A fact that must appear in the record of `anchor`.

    The record starts at a line holding the anchor and ends after `window`
    lines, or before the next line holding another record's anchor.
    """
    return ("near", window, anchor, fact)


def compiler_cases():
    lines, facts = [], []
    for i in range(140):
        row = 1003 + 7 * i
        path = f"src/orders/handler{i}.ts"
        lines.append(
            f"{path}({row},9): error TS2339: Property 'total' does not exist on type 'Order{i}'."
        )
        facts += [near(1, path, f"'Order{i}'"), near(1, path, number(row))]
    lines.append(
        "src/billing/tax.ts(88,3): error TS2322: Type 'string' is not assignable to type 'number'."
    )
    facts += [
        near(1, "src/billing/tax.ts", want)
        for want in ("TS2322", "not assignable to type 'number'", number(88))
    ]
    yield "compiler", ["tsc", "--noEmit", "--pretty", "false"], 2, lines, facts

    lines, facts = [], []
    for i in range(60):
        row = 2011 + 9 * i
        lines += [
            f"queue.c: In function 'drain_{i}':",
            f"queue.c:{row}:14: warning: unused variable 'slot_{i}' [-Wunused-variable]",
            f"{row:5d} |         int slot_{i};",
            "      |             ^~~~~~",
        ]
        facts.append(near(1, f"'slot_{i}'", number(row)))
    lines += [
        "queue.c:4096:12: error: 'struct queue' has no member named 'haed'; did you mean 'head'?",
        " 4096 |     return q->haed;",
        "      |            ^",
    ]
    facts += [
        "has no member named 'haed'",
        "did you mean 'head'",
        number(4096),
        "q->haed",
    ]
    yield "compiler", ["gcc", "-c", "-Wall", "queue.c"], 1, lines, facts

    lines = [f"   Compiling dep-{i} v0.{i}.{i % 7}" for i in range(400)]
    facts = []
    for i in range(5):
        row = 301 + 11 * i
        lines += [
            f"error[E0502]: cannot borrow `ledger_{i}` as mutable because it is also borrowed as immutable",
            f"  --> src/ledger{i}.rs:{row}:5",
            "   |",
            f"{row - 1} |     let first = ledger_{i}.head();",
            "   |                 -------- immutable borrow occurs here",
            f"{row} |     ledger_{i}.push(1);",
            "   |     ^^^^^^^^^^^^^^^^ mutable borrow occurs here",
            "",
        ]
        facts += [
            near(8, f"`ledger_{i}`", want)
            for want in (
                f"src/ledger{i}.rs:{row}:5",
                "immutable borrow occurs here",
                "mutable borrow occurs here",
            )
        ]
    lines.append("error: could not compile `shop` (lib) due to 5 previous errors")
    facts.append("could not compile `shop`")
    yield "compiler", ["cargo", "build"], 101, lines, facts

    lines = [f"gcc -O2 -Wall -c src/unit{i}.c -o obj/unit{i}.o" for i in range(300)]
    lines += [
        "src/unit300.c: In function 'parse':",
        "src/unit300.c:57:9: error: expected ';' before '}' token",
        "make: *** [Makefile:40: obj/unit300.o] Error 1",
    ]
    facts = [
        "src/unit300.c:57:9: error: expected ';' before '}' token",
        "Makefile:40: obj/unit300.o] Error 1",
    ]
    yield "compiler", ["make", "-j1"], 2, lines, facts

    lines = []
    for i in range(30):
        lines.append(f"# shop/internal/part{i}")
        for j in range(8):
            row = 5003 + 13 * (8 * i + j)
            lines.append(f"internal/part{i}/store.go:{row}:2: undefined: field{i}x{j}")
    facts = []
    for i in range(30):
        for j in range(8):
            facts.append(near(1, f"field{i}x{j}", number(5003 + 13 * (8 * i + j))))
    yield "compiler", ["go", "build", "./..."], 1, lines, facts


def go_events(tests):
    """test2json events for (name, passed, output lines) in one package."""
    out = []
    for name, ok, logs in tests:
        out.append({"Action": "run", "Package": "shop", "Test": name})
        out.append(
            {
                "Action": "output",
                "Package": "shop",
                "Test": name,
                "Output": f"=== RUN   {name}\n",
            }
        )
        out += [
            {"Action": "output", "Package": "shop", "Test": name, "Output": s + "\n"}
            for s in logs
        ]
        verdict = "PASS" if ok else "FAIL"
        out.append(
            {
                "Action": "output",
                "Package": "shop",
                "Test": name,
                "Output": f"--- {verdict}: {name} (0.00s)\n",
            }
        )
        out.append(
            {"Action": "pass" if ok else "fail", "Package": "shop", "Test": name}
        )
    out.append({"Action": "output", "Package": "shop", "Output": "FAIL\n"})
    out.append(
        {"Action": "output", "Package": "shop", "Output": "FAIL\tshop\t0.212s\n"}
    )
    out.append({"Action": "fail", "Package": "shop"})
    return [json.dumps(e) for e in out]


def test_cases():
    tests = [(f"TestStock{i}", True, []) for i in range(300)]
    facts = []
    for i, at in enumerate((41, 97, 188, 251)):
        name = f"TestRefund{i}"
        message = f"    refund_test.go:{70 + i}: refund {i} = {900 + i}, want {800 + i}"
        tests.insert(at, (name, False, [message]))
        message = f"refund_test.go:{70 + i}: refund {i} = {900 + i}, want {800 + i}"
        facts.append(near(6, name, message))
    yield "tests", ["go", "test", "-v", "./..."], 1, go_events(tests), facts

    lines = [
        "============================= test session starts ==============================",
        "collected 402 items",
        "",
    ]
    lines += [f"tests/test_api.py::test_route_{i} PASSED" for i in range(400)]
    lines += [
        "tests/test_api.py::test_discount FAILED",
        "tests/test_api.py::test_limit FAILED",
        "",
    ]
    lines += [
        "=================================== FAILURES ===================================",
        "________________________________ test_discount _________________________________",
        "",
        "    def test_discount():",
        ">       assert discount(3, 20, 5) == 55",
        "E       assert 65 == 55",
        "",
        "tests/test_api.py:2210: AssertionError",
        "__________________________________ test_limit __________________________________",
        "",
        "    def test_limit():",
        ">       raise TimeoutError('upstream did not answer in 3s')",
        "E       TimeoutError: upstream did not answer in 3s",
        "",
        "tests/test_api.py:2231: TimeoutError",
        "=========================== short test summary info ============================",
        "FAILED tests/test_api.py::test_discount - assert 65 == 55",
        "FAILED tests/test_api.py::test_limit - TimeoutError: upstream did not answer in 3s",
        "======================== 2 failed, 400 passed in 4.02s =========================",
    ]
    facts = [
        "assert 65 == 55",
        "tests/test_api.py:2210",
        "tests/test_api.py:2231",
        "upstream did not answer in 3s",
        "2 failed, 400 passed",
        "test_discount",
        "test_limit",
    ]
    yield "tests", ["pytest", "-v"], 1, lines, facts

    lines = [
        "   Compiling shop v0.1.0",
        "    Finished `test` profile in 2.11s",
        "     Running unittests src/lib.rs",
        "",
        "running 402 tests",
    ]
    lines += [f"test cart::case_{i} ... ok" for i in range(400)]
    lines += [
        "test cart::rounding ... FAILED",
        "test cart::empty ... FAILED",
        "",
        "failures:",
        "",
        "---- cart::rounding stdout ----",
        "thread 'cart::rounding' panicked at src/cart.rs:310:9:",
        "assertion `left == right` failed: cents drifted",
        "  left: 1999",
        " right: 2000",
        "",
        "---- cart::empty stdout ----",
        "thread 'cart::empty' panicked at src/cart.rs:402:14:",
        "called `Option::unwrap()` on a `None` value",
        "",
        "failures:",
        "    cart::rounding",
        "    cart::empty",
        "",
        "test result: FAILED. 400 passed; 2 failed; 0 ignored; finished in 0.31s",
        "",
        "error: test failed, to rerun pass `--lib`",
    ]
    facts = [
        "src/cart.rs:310:9",
        "cents drifted",
        "left: 1999",
        "right: 2000",
        "src/cart.rs:402:14",
        "on a `None` value",
        "400 passed; 2 failed",
        "cart::empty",
    ]
    yield "tests", ["cargo", "test"], 101, lines, facts

    lines = []
    for i in range(80):
        lines.append(f"PASS src/widgets/panel{i}.test.js")
        lines += [f"  ✓ renders state {i}.{j} (2 ms)" for j in range(4)]
    lines += [
        "FAIL src/checkout/total.test.js",
        "  ● total › applies the coupon once",
        "",
        "    expect(received).toBe(expected) // Object.is equality",
        "",
        "    Expected: 4500",
        "    Received: 4000",
        "",
        "      at Object.toBe (src/checkout/total.test.js:118:24)",
        "",
        "Test Suites: 1 failed, 80 passed, 81 total",
        "Tests:       1 failed, 320 passed, 321 total",
    ]
    facts = [
        "applies the coupon once",
        "Expected: 4500",
        "Received: 4000",
        "src/checkout/total.test.js:118:24",
        "1 failed, 320 passed, 321 total",
    ]
    yield "tests", ["npm", "test"], 1, lines, facts

    tests = [(f"TestQueue{i}", True, []) for i in range(200)]
    events = [json.loads(e) for e in go_events(tests)][:-3]
    crash = [
        "=== RUN   TestWorker",
        "panic: send on closed channel [recovered]",
        "",
        "goroutine 41 [running]:",
        "shop.(*Worker).publish(0xc000122000)",
        "\t/app/worker.go:214 +0x45",
        "FAIL\tshop\t0.040s",
    ]
    events.append({"Action": "run", "Package": "shop", "Test": "TestWorker"})
    events += [
        {
            "Action": "output",
            "Package": "shop",
            "Test": "TestWorker",
            "Output": s + "\n",
        }
        for s in crash
    ]
    events.append({"Action": "fail", "Package": "shop"})
    facts = [
        "TestWorker",
        "panic: send on closed channel",
        "/app/worker.go:214",
        "goroutine 41 [running]",
    ]
    yield (
        "tests",
        ["go", "test", "-v", "./..."],
        2,
        [json.dumps(e) for e in events],
        facts,
    )


def stamp(i):
    return f"2026-12-30T08:{i // 60 % 60:02d}:{i % 60:02d}Z"


def log_cases():
    def routine(n):
        return [
            f"{stamp(i)} INFO request id={5000 + i} path=/api/items status=200 took=4ms"
            for i in range(n)
        ]

    lines = routine(900)
    lines[613] = (
        f"{stamp(613)} ERROR request id=5613 path=/api/pay status=503 took=4ms upstream=ledger"
    )
    facts = [lines[613]]
    yield "logs", ["docker", "logs", "api"], 0, lines, facts

    lines = routine(900)
    facts = []
    for k, at in enumerate((80, 300, 301, 612, 899)):
        lines[at] = (
            f"{stamp(at)} ERROR job={k} failed: {('disk full', 'lock held', 'lock held', 'bad checksum', 'quota exceeded')[k]}"
        )
        facts.append(lines[at])
    yield "logs", ["kubectl", "logs", "worker-0"], 0, lines, facts

    lines = routine(900)
    lines[455] = (
        f"{stamp(455)} INFO request id=5455 path=/api/items status=200 took=30000ms"
    )
    facts = [lines[455]]
    yield "logs", ["docker", "logs", "api"], 0, lines, facts

    lines = routine(500)
    trace = [
        "Traceback (most recent call last):",
        '  File "/srv/app/pay.py", line 77, in charge',
        "    total = order.amount - order.credit",
        "TypeError: unsupported operand type(s) for -: 'int' and 'NoneType'",
    ]
    lines[250:250] = trace
    yield "logs", ["docker", "logs", "pay"], 0, lines, trace

    lines = routine(600)
    lines[40] = f"{stamp(40)} WARN config retries=0 (expected at least 1)"
    lines[41] = f"{stamp(41)} INFO request id=5041 path=/api/items status=404 took=4ms"
    facts = [lines[40], lines[41]]
    yield "logs", ["journalctl", "-u", "api"], 0, lines, facts


def diff_hunk(path, row, context, removed, added):
    head = [
        f"diff --git a/{path} b/{path}",
        "index 1111111..2222222 100644",
        f"--- a/{path}",
        f"+++ b/{path}",
    ]
    body = [
        f"@@ -{row},{len(context) * 2 + len(removed)} +{row},{len(context) * 2 + len(added)} @@"
    ]
    body += [" " + s for s in context]
    body += ["-" + s for s in removed] + ["+" + s for s in added]
    body += [" " + s for s in context]
    return head + body


def diff_cases():
    lines, facts = [], []
    for i in range(30):
        ctx = [f"    step_{i}_{j}()" for j in range(20)]
        old, new = f"    limit_{i} = {i}", f"    limit_{i} = {i + 100}"
        lines += diff_hunk(f"svc/rule{i}.py", 10 + i, ctx, [old], [new])
        facts += [f"svc/rule{i}.py", "-" + old, "+" + new]
    yield "diff", ["git", "diff"], 0, lines, facts

    ctx = [f"  validate_{j}(order)" for j in range(300)]
    lines = diff_hunk(
        "src/auth.js",
        5,
        ctx,
        ["  if (user.isAdmin) return true;"],
        ["  if (!user.isAdmin) return true;"],
    )
    facts = [
        "src/auth.js",
        "-  if (user.isAdmin) return true;",
        "+  if (!user.isAdmin) return true;",
    ]
    yield "diff", ["git", "diff"], 0, lines, facts

    lines, facts = [], []
    for i in range(400):
        lines.append(f'+    "pkg-{i}": "1.0.{i}",')
        facts.append(f'"pkg-{i}": "1.0.{i}"')
    head = [
        "diff --git a/package.json b/package.json",
        "--- a/package.json",
        "+++ b/package.json",
        "@@ -1,2 +1,402 @@",
        " {",
    ]
    yield "diff", ["git", "diff"], 0, head + lines + [" }"], facts


def migration_cases():
    lines = [
        f"== {20260000 + i} AddColumn{i}: migrated (0.01{i % 10}s)" for i in range(300)
    ]
    lines += [
        "== 20260300 BackfillTotals: migrating",
        "StandardError: column orders.total_cents does not exist",
        "/srv/db/migrate/20260300_backfill_totals.rb:14:in `up'",
    ]
    facts = [
        "20260300 BackfillTotals",
        "column orders.total_cents does not exist",
        "20260300_backfill_totals.rb:14",
    ]
    yield "migrations", ["rails", "db:migrate"], 1, lines, facts

    lines = [
        f"src/db/q{i}.ts:{3 + i % 40}:  await db.legacyQuery(sql{i})"
        for i in range(220)
    ]
    facts = [near(2, f"q{i}.ts", f"legacyQuery(sql{i})") for i in range(220)]
    yield "migrations", ["grep", "-rn", "legacyQuery", "src"], 0, lines, facts

    lines = [f"Successfully validated {200} migrations"]
    lines += [f"Migrating schema to version {i} - change {i}" for i in range(1, 181)]
    lines += [
        "WARNING: Migration 181 is irreversible: it drops column legacy_total",
        "Migrating schema to version 181 - drop legacy total",
        "Successfully applied 181 migrations",
    ]
    facts = [
        "drops column legacy_total",
        "Successfully applied 181 migrations",
        "version 181 - drop legacy total",
    ]
    yield "migrations", ["flyway", "migrate"], 0, lines, facts


def cases():
    for make in (compiler_cases, test_cases, log_cases, diff_cases, migration_cases):
        for n, (family, argv, code, lines, facts) in enumerate(make()):
            raw = "".join(line + "\n" for line in lines)
            yield {
                "name": f"{family}-{n}",
                "family": family,
                "argv": argv,
                "exit": code,
                "raw": raw,
                "facts": facts,
            }


def present(text, fact):
    if isinstance(fact, tuple):
        # A digit run inside a longer word is not the number.
        return re.search(rf"(?<!\w){fact[1]}(?!\w)", text) is not None
    # "immutable borrow" must not satisfy "mutable borrow".
    head = r"(?<![A-Za-z])" if fact[:1].isalpha() else ""
    return re.search(head + re.escape(fact), text) is not None


def missing(view, facts):
    """Return the facts not visible in the view after expanding repeat markers."""
    try:
        lines = list(measure.expand(view))
    except (ValueError, StopIteration):
        lines = view.splitlines()
    text = "\n".join(lines)
    anchors = {f[2] for f in facts if isinstance(f, tuple) and f[0] == "near"}
    owners = [{a for a in anchors if a in line} for line in lines]

    def record(start, window, anchor):
        end = start + 1
        while end < min(start + window, len(lines)) and owners[end] <= {anchor}:
            end += 1
        return "\n".join(lines[start:end])

    lost = []
    for fact in facts:
        if isinstance(fact, tuple) and fact[0] == "near":
            _, window, anchor, want = fact
            found = any(
                present(record(i, window, anchor), want)
                for i, line in enumerate(lines)
                if anchor in line
            )
            if not found:
                lost.append(f"{anchor} -> {want}")
        elif not present(text, fact):
            lost.append(str(fact))
    return lost


def facts_digest(facts):
    """Pin a case's requirements: a changed list needs a new record file."""
    return hashlib.sha256(json.dumps(facts).encode()).hexdigest()


def baseline(case):
    if case["argv"][:2] == ["go", "test"]:
        return "".join(
            json.loads(x).get("Output", "") for x in case["raw"].splitlines()
        )
    return case["raw"]


def evaluate(inputs):
    import tiktoken

    encoders = {name: tiktoken.get_encoding(name) for name in measure.ENCODINGS}
    sent = [{k: c[k] for k in ("argv", "exit", "raw")} for c in inputs]
    out = subprocess.run(
        ["go", "run", "./benchmarks/replay"],
        cwd=ROOT,
        check=True,
        env=dict(os.environ, TOKENSAVER_ANALYTICS="off"),
        text=True,
        input="".join(json.dumps(c) + "\n" for c in sent),
        stdout=subprocess.PIPE,
    ).stdout.splitlines()
    rows = []
    for case, line in zip(inputs, out, strict=True):
        result = json.loads(line)
        raw = baseline(case)
        shown = result["result"]
        view = shown
        if result["id"]:
            if result["recalled"] != hashlib.sha256(raw.encode()).hexdigest():
                raise ValueError("recall differs: " + case["name"])
            shown = shown.replace(result["id"], "a193bf724de0")
            view = shown.rsplit("\n… ", 1)[0]
        lost = missing(view, case["facts"])
        row = {
            "name": case["name"],
            "family": case["family"],
            "sha256": hashlib.sha256(case["raw"].encode()).hexdigest(),
            "path": "guard"
            if result["guarded"]
            else "raw"
            if shown == raw
            else result["filter"],
            "recall": bool(result["id"]),
            "facts": len(case["facts"]),
            "facts_sha256": facts_digest(case["facts"]),
            "lost": len(lost),
            "lost_sample": lost[:3],
        }
        for name, encoder in encoders.items():
            row[name] = [len(encoder.encode_ordinary(s)) for s in (raw, shown)]
        rows.append(row)
    return rows


def totals(rows):
    out = {}
    for name in measure.ENCODINGS:
        before = sum(r[name][0] for r in rows)
        after = sum(r[name][1] for r in rows)
        out[name] = {
            "original": before,
            "returned": after,
            "reduction": round(100 * (1 - after / before), 2),
        }
    out["cases"] = len(rows)
    out["cases_with_lost_facts"] = sum(r["lost"] > 0 for r in rows)
    out["cases_90"] = sum(r["o200k_base"][1] <= r["o200k_base"][0] / 10 for r in rows)
    return out


if __name__ == "__main__":
    rows = evaluate(list(cases()))
    print(json.dumps({"totals": totals(rows), "rows": rows}, indent=1))
