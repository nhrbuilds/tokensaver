"""Unseen workloads for the Layer B holdout suite.

Each workload is authored before it is recorded and states the facts a reader
needs. Nothing here is tuned against: a case that fails becomes a regression
fixture under benchmarks/regressions/ and a fresh workload replaces it. Run
from the repository root:

    python3 -B benchmarks/holdout_suite.py > benchmarks/holdout-suite.json
"""

import json

from holdout import evaluate, near, number, totals


def stamp(i):
    return f"2026-12-30T09:{i // 60 % 60:02d}:{i % 60:02d}Z"


def maven_lines(n):
    lines = [
        "[INFO] Scanning for projects...",
        "[INFO] Building shop-api 1.0.0",
        "[INFO] BUILD FAILURE",
    ]
    for i in range(1, n + 1):
        lines += [
            f"[ERROR] /w/src/main/java/App.java:[{i},5] cannot find symbol",
            f"[ERROR]   symbol: variable value{i}",
            "[ERROR]   location: class App",
        ]
    lines += [f"[ERROR] {n} errors", "[ERROR] -> [Help 1]"]
    return lines


def gradle_lines(n, ext="kt"):
    lines = ["> Task :compileKotlin FAILED"]
    for i in range(1, n + 1):
        lines.append(
            f"  /w/src/main/{ext}/App.{ext}:{i}: error: unresolved reference: value{i}"
        )
    lines += ["", f"  {n} errors"]
    return lines


def diff_hunk(path, row, context, removed, added):
    body = [f"@@ -{row},{len(context) * 2 + len(removed)} +{row},{len(context) * 2 + len(added)} @@"]
    body += [" " + s for s in context]
    body += ["-" + s for s in removed] + ["+" + s for s in added]
    body += [" " + s for s in context]
    return [
        f"diff --git a/{path} b/{path}",
        "index 1111111..2222222 100644",
        f"--- a/{path}",
        f"+++ b/{path}",
    ] + body


def case(argv, code, lines, facts):
    return argv, code, lines, facts


def types_cases():
    lines = [f'app/views{i}.py:{12 + i}: note: Revealed type is "builtins.int"' for i in range(220)]
    lines += [
        'app/pay.py:412: error: Argument 1 to "charge" has incompatible type "str"; expected "int"  [arg-type]',
        'app/pay.py:977: error: "Order" has no attribute "totl"; maybe "total"?  [attr-defined]',
        "Found 2 errors in 1 file (checked 221 source files)",
    ]
    yield case(["mypy", "app"], 1, lines, [
        near(1, "app/pay.py:412", 'expected "int"'),
        near(1, "app/pay.py:977", 'maybe "total"'),
        "Found 2 errors in 1 file",
    ])
    lines = []
    for i in range(30):
        lines.append(
            f"src/handlers/order{i}.py:{40 + i}: error: Incompatible return value type "
            f'(got "int", expected "str")  [return-value]'
        )
    lines.append("Found 30 errors in 30 files (checked 200 source files)")
    yield case(["mypy", "src"], 1, lines, [
        near(1, f"order{i}.py", number(40 + i)) for i in (0, 11, 29)
    ] + ["Found 30 errors in 30 files"])
    lines = [
        "src/tax.py:9: error: Missing return statement  [return]",
        "Found 1 error in 1 file (checked 1 source file)",
    ]
    yield case(["mypy", "src/tax.py"], 1, lines, [
        "src/tax.py:9", "Missing return statement", "[return]", "Found 1 error in 1 file",
    ])
    yield case(["mypy", "."], 0, ["Success: no issues found in 12 source files"], [
        "Success: no issues found in 12 source files",
    ])


def lint_cases():
    def report(n):
        lines, facts = [], []
        for i in range(n):
            path = f"/repo/src/panel{i}.js"
            lines += [
                path,
                f"  {7 + i}:5  warning  'tmp{i}' is assigned a value but never used  no-unused-vars",
                "",
            ]
            facts.append(near(2, path, f"'tmp{i}'"))
        return lines, facts

    lines, facts = report(40)
    lines += ["/repo/src/cart.js", "  91:11  error  'subtotal' is not defined  no-undef", "", "✖ 41 problems (1 error, 40 warnings)"]
    facts += [near(2, "/repo/src/cart.js", "'subtotal' is not defined"), "1 error, 40 warnings"]
    yield case(["eslint", "src"], 1, lines, facts)

    lines, facts = report(5)
    lines += ["✖ 5 problems (0 errors, 5 warnings)"]
    facts.append("5 problems (0 errors, 5 warnings)")
    yield case(["eslint", "src"], 0, lines, facts)

    lines = [
        "/repo/src/single.js",
        "  1:1  error  Parsing error: Unexpected token  ",
        "",
        "✖ 1 problem (1 error, 0 warnings)",
    ]
    yield case(["eslint", "src/single.js"], 1, lines, [
        "Parsing error: Unexpected token", "1 problem (1 error, 0 warnings)",
    ])
    yield case(["eslint", "src"], 0, [], [])


def tsc_cases():
    lines, facts = [], []
    defs = [
        ("TS2322", "Type 'string' is not assignable to type 'number'"),
        ("TS2339", "Property 'total' does not exist on type 'Order'"),
        ("TS2304", "Cannot find name 'shoppingCart'"),
    ]
    for i in range(40):
        code, msg = defs[i % len(defs)]
        path = f"src/orders/mod{i}.ts"
        row = 12 + i * 3
        lines.append(f"{path}({row},9): error {code}: {msg}.")
        facts += [near(1, path, code), near(1, path, number(row))]
    yield case(["tsc", "--noEmit"], 1, lines, facts)

    lines = [
        "src/auth.ts(88,3): error TS2322: Type 'string' is not assignable to type 'number'.",
        "src/auth.ts(90,7): error TS2339: Property 'token' does not exist on type 'Session'.",
    ]
    yield case(["tsc", "--noEmit"], 1, lines, [
        near(1, "src/auth.ts", number(88)), near(1, "src/auth.ts", "TS2339"),
    ])
    yield case(["tsc", "--noEmit"], 0, [], [])
    lines = [
        f"src/deep/feature{i}.tsx({100 + i},5): error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'."
        for i in range(6)
    ]
    yield case(["tsc", "--noEmit"], 1, lines, [
        near(1, f"feature{i}.tsx", number(100 + i)) for i in (0, 5)
    ])


def gcc_cases():
    lines, facts = [], []
    for i in range(50):
        row = 21 + 7 * i
        lines += [
            f"net.c: In function 'route_{i}':",
            f"net.c:{row}:14: warning: unused variable 'tmp_{i}' [-Wunused-variable]",
            f"{row:5d} |         int tmp_{i};",
            "      |             ^~~~~~",
        ]
        facts.append(near(1, f"'tmp_{i}'", number(row)))
    lines += [
        "net.c:4096:12: error: 'struct route' has no member named 'nex'; did you mean 'next'?",
        " 4096 |     return r->nex;",
        "      |            ^",
    ]
    facts += ["has no member named 'nex'", "did you mean 'next'", number(4096)]
    yield case(["gcc", "-c", "-Wall", "net.c"], 1, lines, facts)

    lines = [f"util.c:{30 + i}:9: warning: comparison between signed and unsigned integer expressions [-Wsign-compare]" for i in range(12)]
    lines += ["util.c:60:9: error: expected ';' before '}' token"]
    yield case(["gcc", "-c", "-Wall", "util.c"], 1, lines, [
        near(1, "util.c:60", "expected ';'"), near(1, "util.c:30", "comparison between signed and unsigned"),
    ])

    lines = ["parser.c:12:5: error: unknown type name 'token_t'"]
    yield case(["gcc", "-c", "parser.c"], 1, lines, ["unknown type name 'token_t'"])

    lines = [f"main.c:{10 + i}: warning: unused parameter 'argc' [-Wunused-parameter]" for i in range(8)]
    yield case(["gcc", "-c", "main.c"], 0, lines, [near(1, "main.c:10", "unused parameter")])


def cargo_build_cases():
    lines = [f"   Compiling dep-{i} v0.{i % 9}.{i % 7}" for i in range(300)]
    facts = []
    for i in range(4):
        row = 301 + 11 * i
        lines += [
            f"error[E0502]: cannot borrow 'ledger_{i}' as mutable because it is also borrowed as immutable",
            f"  --> src/ledger{i}.rs:{row}:5",
            "   |",
            f"{row - 1} |     let first = ledger_{i}.head();",
            "   |                 -------- immutable borrow occurs here",
            f"{row} |     ledger_{i}.push(1);",
            "   |     ^^^^^^^^^^^^^^^^ mutable borrow occurs here",
            "",
        ]
        facts += [near(8, f"'ledger_{i}'", want) for want in (
            f"src/ledger{i}.rs:{row}:5", "immutable borrow occurs here", "mutable borrow occurs here",
        )]
    lines.append("error: could not compile 'shop' (lib) due to 4 previous errors")
    facts.append("could not compile 'shop'")
    yield case(["cargo", "build"], 101, lines, facts)

    lines = ["   Compiling shop v0.1.0 (/w/shop)"] + [
        f"warning: unused variable: 'total'\n --> src/lib.rs:{i}:9" for i in range(1, 20)
    ]
    lines.append("    Finished dev profile [unoptimized + debuginfo] target(s) in 2.10s")
    yield case(["cargo", "build"], 0, lines, [
        "unused variable: 'total'", "src/lib.rs:1:9", "Finished dev profile",
    ])

    lines = [
        "error[E0308]: mismatched types",
        " --> src/main.rs:5:18",
        "error: aborting due to 1 previous error",
    ]
    yield case(["cargo", "build"], 101, lines, ["E0308", "src/main.rs:5:18", "aborting due to 1 previous error"])

    lines = []
    for i in range(6):
        lines += ["warning: unnecessary 'clone' on 'value'", f"  --> src/parse{i}.rs:{10 + i}:7"]
    lines += ["warning: 'shop' (lib) generated 6 warnings"]
    yield case(["cargo", "clippy"], 0, lines, [
        "unnecessary 'clone' on 'value'", "src/parse3.rs", "generated 6 warnings",
    ])


def make_cases():
    lines, facts = [], []
    for i in range(20):
        lines += [
            f"make[1]: Entering directory '/home/dev/shop/pkg/mod{i}'",
            f"gcc -O2 -Wall -c src/mod{i}_part1.c -o build/mod{i}_part1.o",
            f"make[1]: Leaving directory '/home/dev/shop/pkg/mod{i}'",
        ]
    lines += [
        "src/main.c: In function 'main':",
        "src/main.c:57:9: error: expected ';' before '}' token",
        "make: *** [Makefile:40: obj/main.o] Error 1",
    ]
    facts += [
        "src/main.c: In function 'main':",
        "src/main.c:57:9: error: expected ';' before '}' token",
        "Makefile:40: obj/main.o] Error 1",
    ]
    yield case(["make", "-j1"], 2, lines, facts)

    lines = [
        "make[1]: Entering directory '/w/pkg/a'",
        "cc -c a.c",
        "make[1]: Leaving directory '/w/pkg/a'",
        "make[2]: Entering directory '/w/pkg/b'",
        "cc -c b.c",
        "make[2]: Leaving directory '/w/pkg/b'",
        "cc -o app a.o b.o",
    ]
    yield case(["make"], 0, lines, ["/w/pkg/a", "/w/pkg/b", "cc -o app a.o b.o"])

    lines = ["cc -c broken.c", "broken.c:4:1: error: expected declaration or statement at end of input", "make: *** [Makefile:12: broken.o] Error 1"]
    yield case(["make"], 2, lines, ["broken.c:4:1", "Error 1"])

    lines, facts = [], []
    for job in range(12):
        lines.append(f"make[{job % 3}]: Entering directory '/w/tree/d{job}'")
        lines.append(f"[{job}] Building target {job}")
        lines.append(f"make[{job % 3}]: Leaving directory '/w/tree/d{job}'")
        facts.append(near(3, f"d{job}'", f"Building target {job}"))
    yield case(["make", "-j4"], 0, lines, facts)


def go_build_cases():
    lines = [f"# shop/internal/part{i}" for i in range(20)]
    facts = []
    for i in range(20):
        for j in range(4):
            row = 1003 + 13 * (4 * i + j)
            lines.append(f"internal/part{i}/store.go:{row}:2: undefined: field{i}x{j}")
            facts.append(near(1, f"field{i}x{j}", number(row)))
    yield case(["go", "build", "./..."], 1, lines, facts)

    lines = [
        "internal/auth/token.go:88:12: undefined: signingKey",
        "internal/auth/token.go:91:5: too many arguments in call to verify",
    ]
    yield case(["go", "build", "./..."], 1, lines, ["undefined: signingKey", "too many arguments in call to verify"])

    yield case(["go", "vet", "./..."], 0, [], [])
    lines = [
        "cmd/app/main.go:12:2: unreachable code",
        "cmd/app/main.go:19:6: printf call needs 1 arg but has 2 args",
    ]
    yield case(["go", "vet", "./..."], 1, lines, ["unreachable code", "printf call needs 1 arg but has 2 args"])


def maven_cases():
    yield case(["mvn", "test"], 1, maven_lines(30), [
        "cannot find symbol",
        "symbol: variable value17",
        "location: class App",
        "30 errors",
    ])
    yield case(["mvn", "compile"], 1, maven_lines(2), [
        "symbol: variable value1", "symbol: variable value2", "2 errors",
    ])
    lines = ["[INFO] Scanning for projects..."] + [
        f"[INFO] Downloading from central: https://repo.maven.apache.org/maven2/org/x/lib{i}/1.0/lib{i}-1.0.jar"
        for i in range(80)
    ] + ["[INFO] BUILD SUCCESS", "[INFO] Total time:  4.2 s"]
    yield case(["mvn", "compile"], 0, lines, ["BUILD SUCCESS", "Total time:  4.2 s"])
    lines = [
        "[INFO] BUILD FAILURE",
        "[ERROR] Failed to execute goal on project shop: Could not resolve dependencies for project shop:jar:1.0",
        "[ERROR] Could not find artifact org.missing:lib:jar:1.2 in central",
    ]
    yield case(["mvn", "test"], 1, lines, ["Could not resolve dependencies", "org.missing:lib:jar:1.2"])


def gradle_cases():
    yield case(["gradle", "test"], 1, gradle_lines(25), [
        near(1, "App.kt:5", "unresolved reference: value5"),
        "unresolved reference: value24", "25 errors",
    ])
    yield case(["gradle", "compileKotlin"], 1, gradle_lines(1), [
        "App.kt:1", "unresolved reference: value1",
    ])
    lines = ["> Task :compileKotlin", "> Task :compileJava", "> Task :test", "BUILD SUCCESSFUL in 3s"]
    yield case(["gradle", "build"], 0, lines, ["compileKotlin", "test", "BUILD SUCCESSFUL in 3s"])
    lines = [
        "> Task :compileTestKotlin FAILED",
        "  /w/src/test/kotlin/OrderTest.kt:42: error: type mismatch: inferred type is String but Int was expected",
        "",
        "  1 error",
        "FAILURE: Build failed with an exception.",
    ]
    yield case(["gradle", "test"], 1, lines, [
        "OrderTest.kt:42", "type mismatch: inferred type is String but Int was expected", "Build failed with an exception",
    ])


def go_test_cases():
    def events(tests, package="shop"):
        out = []
        for name, ok, logs in tests:
            out.append({"Action": "run", "Package": package, "Test": name})
            out.append({"Action": "output", "Package": package, "Test": name, "Output": f"=== RUN   {name}\n"})
            out += [{"Action": "output", "Package": package, "Test": name, "Output": s + "\n"} for s in logs]
            verdict = "PASS" if ok else "FAIL"
            out.append({"Action": "output", "Package": package, "Test": name, "Output": f"--- {verdict}: {name} (0.00s)\n"})
            out.append({"Action": "pass" if ok else "fail", "Package": package, "Test": name})
        out.append({"Action": "output", "Package": package, "Output": "FAIL\n"})
        out.append({"Action": "output", "Package": package, "Output": f"FAIL\t{package}\t0.212s\n"})
        out.append({"Action": "fail", "Package": package})
        return [json.dumps(e) for e in out]

    tests = [(f"TestStock{i}", True, []) for i in range(300)]
    facts = []
    for i, at in enumerate((41, 97, 188, 251)):
        name = f"TestRefund{i}"
        message = f"    refund_test.go:{70 + i}: refund {i} = {900 + i}, want {800 + i}"
        tests.insert(at, (name, False, [message]))
        facts.append(near(6, name, message.strip()))
    yield case(["go", "test", "-v", "./..."], 1, events(tests), facts)

    tests = [(f"TestParse{i}", True, []) for i in range(20)] + [("TestParseEdge", False, ["    parse_test.go:12: got 0, want 1"])]
    yield case(["go", "test", "-v", "./..."], 1, events(tests), [
        "TestParseEdge", "parse_test.go:12: got 0, want 1",
    ])

    tests = [(f"TestOk{i}", True, []) for i in range(150)]
    out = events(tests)
    out = [x.replace('"Action": "fail"', '"Action": "pass"').replace("FAIL\\n", "ok\\n") for x in out]
    yield case(["go", "test", "-v", "./..."], 0, out, ["ok"])
    messages = [
        "    balance_test.go:31: balance = -5, want 0",
        '    balance_test.go:44: currency = "", want "USD"',
    ]
    tests = [(f"TestLedger{i}", True, []) for i in range(40)] + [
        ("TestBalance", False, [messages[0]]), ("TestCurrency", False, [messages[1]]),
    ]
    yield case(["go", "test", "-v", "./..."], 1, events(tests), [
        "TestBalance", "balance = -5, want 0", "TestCurrency", 'currency = "", want "USD"',
    ])


def pytest_cases():
    lines = []
    for i in range(60):
        lines.append(f"tests/test_billing.py::test_item_{i} PASSED")
    lines += [
        "tests/test_billing.py::test_discount FAILED",
        "=================================== FAILURES ===================================",
        "_______________________________ test_discount ________________________________",
        "",
        "    def test_discount():",
        ">       assert discount(3, 20, 5) == 55",
        "E       assert 65 == 55",
        "",
        "tests/test_billing.py:2210: AssertionError",
        "=========================== short test summary info ============================",
        "FAILED tests/test_billing.py::test_discount - assert 65 == 55",
        "========================= 1 failed, 60 passed in 1.42s =========================",
    ]
    yield case(["pytest", "-v"], 1, lines, [
        "test_discount", "assert 65 == 55", "1 failed, 60 passed in 1.42s",
    ])

    lines = [
        "tests/test_orders.py::test_total PASSED",
        "tests/test_orders.py::test_tax FAILED",
        "E       assert 1200 == 1250",
        "tests/test_orders.py:41: AssertionError",
        "1 failed, 1 passed in 0.08s",
    ]
    yield case(["pytest", "-v"], 1, lines, ["test_tax", "assert 1200 == 1250", "1 failed, 1 passed"])

    lines = [f"tests/test_shipping.py::test_zone_{i} PASSED" for i in range(200)] + [
        "200 passed in 2.05s"
    ]
    yield case(["pytest", "-v"], 0, lines, ["test_zone_0", "test_zone_199", "200 passed in 2.05s"])

    lines = [
        "==================================== ERRORS ====================================",
        "____________________ ERROR collecting tests/test_views.py _____________________",
        "ImportError while importing test module '/w/tests/test_views.py'.",
        "E   ModuleNotFoundError: No module named 'billing'",
        "!!!!!!!!!!!!!!!!!!! Interrupted: 1 error during collection !!!!!!!!!!!!!!!!!!!!",
    ]
    yield case(["pytest", "-v"], 2, lines, [
        "ModuleNotFoundError: No module named 'billing'", "Interrupted: 1 error during collection",
    ])


def cargo_test_cases():
    lines = [f"test tests::case_{i} ... ok" for i in range(400)]
    lines += [
        "test cart::rounding ... FAILED",
        "---- cart::rounding stdout ----",
        "thread 'cart::rounding' panicked at src/cart.rs:310:9:",
        "assertion 'left == right' failed: cents drifted",
        "  left: 1999",
        " right: 2000",
        "failures:",
        "    cart::rounding",
        "test result: FAILED. 400 passed; 1 failed; 0 ignored; finished in 0.31s",
        "error: test failed, to rerun pass '--lib'",
    ]
    yield case(["cargo", "test"], 101, lines, [
        "src/cart.rs:310:9", "cents drifted", "400 passed; 1 failed", "error: test failed",
    ])
    lines = [f"test tests::tiny_{i} ... ok" for i in range(3)] + ["test result: ok. 3 passed; 0 failed; 0 ignored"]
    yield case(["cargo", "test"], 0, lines, ["3 passed; 0 failed"])
    lines = [f"test tests::many_{i} ... ok" for i in range(250)] + ["test result: ok. 250 passed; 0 failed; 2 ignored; finished in 1.02s"]
    yield case(["cargo", "test"], 0, lines, ["250 passed; 0 failed; 2 ignored"])
    lines = [
        "test auth::expiry ... FAILED",
        "assertion failed: token.is_expired()",
        "src/auth.rs:88:9",
        "test result: FAILED. 12 passed; 1 failed; 0 ignored",
    ]
    yield case(["cargo", "test"], 101, lines, ["auth::expiry", "token.is_expired()", "12 passed; 1 failed"])


def npm_test_cases():
    lines = []
    for i in range(60):
        lines.append(f"PASS src/widgets/panel{i}.test.js")
        lines += [f"  ✓ renders state {i}.{j} (2 ms)" for j in range(3)]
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
        "Test Suites: 1 failed, 60 passed, 61 total",
        "Tests:       1 failed, 180 passed, 181 total",
    ]
    yield case(["npm", "test"], 1, lines, [
        "applies the coupon once", "Expected: 4500", "Received: 4000",
        "src/checkout/total.test.js:118:24", "1 failed, 180 passed, 181 total",
    ])
    lines = [f"PASS src/util/date{i}.test.js" for i in range(30)] + [
        "Test Suites: 30 passed, 30 total", "Tests:       90 passed, 90 total",
    ]
    yield case(["npm", "test"], 0, lines, ["Test Suites: 30 passed, 30 total", "Tests:       90 passed, 90 total"])
    lines = [
        "FAIL src/auth/login.test.js",
        "  ● login › rejects an empty password",
        "    Expected: 401",
        "    Received: 500",
        "Tests:       1 failed, 4 passed, 5 total",
    ]
    yield case(["npm", "test"], 1, lines, ["rejects an empty password", "Expected: 401", "Received: 500", "1 failed, 4 passed"])
    lines = [
        "FAIL src/cart/add.test.js",
        "  ● add › ignores stock",
        "    Expected: 3",
        "    Received: 4",
        "FAIL src/cart/remove.test.js",
        "  ● remove › keeps negatives",
        "    Expected: 0",
        "    Received: -1",
        "Tests:       2 failed, 40 passed, 42 total",
    ]
    yield case(["npm", "test"], 1, lines, [
        "ignores stock", "Expected: 3", "keeps negatives", "Expected: 0", "2 failed, 40 passed, 42 total",
    ])


def unittest_cases():
    lines = [f"test_step_{i} (tests.test_jobs.JobTests) ... ok" for i in range(60)]
    lines += [
        "test_refund (tests.test_jobs.JobTests) ... FAIL",
        "======================================================================",
        "FAIL: test_refund (tests.test_jobs.JobTests)",
        "----------------------------------------------------------------------",
        "Traceback (most recent call last):",
        '  File "tests/test_jobs.py", line 44, in test_refund',
        "    self.assertEqual(refund, 55)",
        "AssertionError: 65 != 55",
        "----------------------------------------------------------------------",
        "Ran 61 tests in 0.041s",
        "",
        "FAILED (failures=1)",
    ]
    yield case(["python3", "-m", "unittest", "-v", "tests.test_jobs"], 1, lines, [
        "test_refund", "AssertionError: 65 != 55", "FAILED (failures=1)", "Ran 61 tests",
    ])
    lines = [f"test_a_{i} (tests.test_mod.ModTests) ... ok" for i in range(12)] + [
        "----------------------------------------------------------------------",
        "Ran 12 tests in 0.004s",
        "",
        "OK",
    ]
    yield case(["python3", "-m", "unittest", "-v", "tests.test_mod"], 0, lines, ["Ran 12 tests", "OK"])
    lines = [
        "test_one (tests.test_small.Case) ... ok",
        "test_two (tests.test_small.Case) ... ok",
        "----------------------------------------------------------------------",
        "Ran 2 tests in 0.001s",
        "OK",
    ]
    yield case(["python3", "-m", "unittest", "-v", "tests.test_small"], 0, lines, ["test_one", "test_two", "OK"])
    lines = [
        "test_parse (tests.test_reader.Case) ... FAIL",
        "FAIL: test_parse (tests.test_reader.Case)",
        "AssertionError: b'' != b'ok'",
        "----------------------------------------------------------------------",
        "Ran 1 test in 0.002s",
        "FAILED (failures=1)",
    ]
    yield case(["python3", "-m", "unittest", "-v", "tests.test_reader"], 1, lines, [
        "test_parse", "AssertionError: b'' != b'ok'", "FAILED (failures=1)",
    ])


def log_cases():
    def routine(n):
        return [
            f"{stamp(i)} INFO request id={5000 + i} path=/api/items status=200 took=4ms"
            for i in range(n)
        ]

    for name, argv in (("docker", ["docker", "logs", "api"]), ("kubectl", ["kubectl", "logs", "worker-0"]), ("journal", ["journalctl", "-u", "api"])):
        lines = routine(700)
        at = 411
        lines[at] = f"{stamp(at)} ERROR request id=5411 path=/api/pay status=503 took=30000ms upstream=ledger"
        yield case(argv, 0, lines, [lines[at]])

        lines = routine(60)
        lines[20] = f"{stamp(20)} ERROR job=7 failed: disk full"
        lines[21] = f"{stamp(21)} INFO retry job=7 attempt=1"
        yield case(argv, 0, lines, [lines[20], lines[21]])

        lines = routine(300)
        yield case(argv, 0, lines, [lines[0], lines[299]])

    lines = routine(500)
    trace = [
        "Traceback (most recent call last):",
        '  File "/srv/app/pay.py", line 77, in charge',
        "    total = order.amount - order.credit",
        "TypeError: unsupported operand type(s) for -: 'int' and 'NoneType'",
    ]
    lines[250:250] = trace
    yield case(["docker", "logs", "pay"], 0, lines, trace)


def diff_cases():
    lines, facts = [], []
    for i in range(25):
        ctx = [f"    step_{i}_{j}()" for j in range(18)]
        old, new = f"    limit_{i} = {i}", f"    limit_{i} = {i + 100}"
        lines += diff_hunk(f"svc/rule{i}.py", 10 + i, ctx, [old], [new])
        facts += [f"svc/rule{i}.py", "-" + old, "+" + new]
    yield case(["git", "diff"], 0, lines, facts)

    ctx = [f"  validate_{j}(order)" for j in range(200)]
    lines = diff_hunk("src/auth.js", 5, ctx, ["  if (user.isAdmin) return true;"], ["  if (!user.isAdmin) return true;"])
    yield case(["git", "diff"], 0, lines, [
        "src/auth.js", "-  if (user.isAdmin) return true;", "+  if (!user.isAdmin) return true;",
    ])

    lines, facts = [], []
    for i in range(150):
        lines += [f"-old_{i} = {i}", f"+new_{i} = {i + 1}"]
        facts.append(f"+new_{i} = {i + 1}")
    lines = ["diff --git a/conf/app.ini b/conf/app.ini", "--- a/conf/app.ini", "+++ b/conf/app.ini", "@@ -1,150 +1,150 @@"] + lines
    yield case(["git", "diff"], 0, lines, facts)

    lines = diff_hunk("docs/readme.md", 1, ["# Shop", ""], ["Old intro"], ["New intro"])
    yield case(["git", "diff"], 0, lines, ["docs/readme.md", "-Old intro", "+New intro"])


def status_cases():
    lines = [
        "On branch feature/pricing",
        "Your branch is ahead of 'origin/feature/pricing' by 2 commits.",
        "  (use \"git push\" to publish your local commits)",
        "",
        "Changes not staged for commit:",
        "  (use \"git add <file>...\" to update what will be committed)",
        "\tmodified:   src/pricing/total.go",
        "\tmodified:   src/pricing/tax.go",
        "\tdeleted:    src/pricing/old.go",
        "",
        "Untracked files:",
        "\tcmd/debug.go",
        "\tdocs/notes.md",
    ]
    yield case(["git", "status"], 0, lines, [
        "On branch feature/pricing", "modified:   src/pricing/total.go", "deleted:    src/pricing/old.go", "cmd/debug.go",
    ])

    lines = ["On branch main", "nothing to commit, working tree clean"]
    yield case(["git", "status"], 0, lines, ["nothing to commit, working tree clean"])

    lines = ["On branch release", "Changes to be committed:"]
    lines += [f"\tmodified:   pkg/file{i}.go" for i in range(60)]
    yield case(["git", "status"], 0, lines, ["On branch release", "modified:   pkg/file0.go", "modified:   pkg/file59.go"])

    lines = [
        "On branch dev",
        "Changes to be committed:",
        "\tnew file:   src/new.go",
        "Changes not staged for commit:",
        "\tmodified:   src/new.go",
        "\tmodified:   src/other.go",
    ]
    yield case(["git", "status"], 0, lines, ["new file:   src/new.go", "modified:   src/new.go", "modified:   src/other.go"])


def log_cases_git():
    lines = []
    for i in range(80):
        sha = f"{i:040x}"
        lines += [
            f"commit {sha}",
            "Author: Dev <dev@example.com>",
            f"Date:   Mon Dec {(i % 28) + 1:02d} 10:00:00 2026 +0000",
            "",
            f"    Change module {i} to use the new client",
        ]
    yield case(["git", "log"], 0, lines, [
        near(5, f"{0:040x}", "Change module 0 to use the new client"),
        near(5, f"{79:040x}", "Change module 79 to use the new client"),
    ])

    lines = [
        "commit abcdef1234567890abcdef1234567890abcdef12",
        "Author: Dev <dev@example.com>",
        "Date:   Tue Dec 30 09:00:00 2026 +0000",
        "",
        "    Fix overflow in totals",
        "    ",
        "    The total was computed in int32 and wrapped above 2B.",
    ]
    yield case(["git", "log"], 0, lines, ["Fix overflow in totals", "wrapped above 2B"])

    lines = [
        "commit 1111111111111111111111111111111111111111",
        "Merge: aaa bbb",
        "Author: Dev <dev@example.com>",
        "Date:   Wed Dec 31 09:00:00 2026 +0000",
        "",
        "    Merge pull request #42 from feature/tax",
    ]
    yield case(["git", "log"], 0, lines, ["Merge pull request #42 from feature/tax"])

    lines = [
        "commit 2222222222222222222222222222222222222222",
        "Author: Dev <dev@example.com>",
        "Date:   Thu Jan 1 09:00:00 2026 +0000",
        "",
        "    Add retry budget",
    ]
    yield case(["git", "log", "-1"], 0, lines, ["Add retry budget", "Dev <dev@example.com>"])


def grep_cases():
    lines, facts = [], []
    for i in range(30):
        path = f"internal/service/svc{i}.go"
        for j in range(4):
            row = 10 + j * 7
            line = f"{path}:{row}:func handler{i}_{j}() {{ return legacyQuery({j}) }}"
            lines.append(line)
            facts.append(near(1, path, f"legacyQuery({j})"))
    yield case(["grep", "-rn", "legacyQuery", "src"], 1, lines, facts)

    lines = ["src/app.js:3:const legacy = legacyQuery()", "src/util.js:9:legacyQuery()"]
    yield case(["grep", "-rn", "legacyQuery", "src"], 0, lines, ["src/app.js:3", "src/util.js:9"])

    lines = [f"cmd/tool.go:{100 + i}:legacyQuery(\"bulk\")" for i in range(120)]
    yield case(["grep", "-rn", "legacyQuery", "cmd"], 0, lines, [
        near(1, "cmd/tool.go", "legacyQuery(\"bulk\")"),
    ])

    lines = ["docs/guide.md:12:legacyQuery is deprecated"]
    yield case(["grep", "-rn", "legacyQuery", "docs"], 0, lines, ["docs/guide.md:12"])


def tree_cases():
    lines = [".", "├── docs"] + [f"│   ├── doc{i}.md" for i in range(8)]
    lines += ["├── src", "│   ├── main.go", "│   └── util.go", "└── README.md"]
    yield case(["tree"], 0, lines, ["docs", "doc0.md", "main.go", "README.md"])

    lines = [".", "├── node_modules"] + [f"│   ├── pkg{i}" for i in range(200)] + ["└── index.js"]
    yield case(["tree", "-L", "2"], 0, lines, ["node_modules", "index.js"])
    yield case(["tree"], 0, [".", "└── only.txt"], ["only.txt"])
    yield case(["tree"], 0, [".", "├── a", "│   ├── x.go", "│   ├── y.go", "│   └── z.go"], ["x.go", "y.go", "z.go"])


def find_cases():
    lines = [f"./src/dir00/file{i:03d}.go" for i in range(120)]
    yield case(["find", ".", "-name", "*.go"], 0, lines, [
        "src/dir00/", "file000.go", "file119.go",
    ])
    lines = [
        "./src/api/auth.go", "./src/api/user.go", "./src/api/token.go",
        "./src/db/conn.go", "./src/db/migrate.go",
    ]
    yield case(["find", "src", "-name", "*.go"], 0, lines, ["auth.go", "migrate.go"])
    lines = [f"./vendor/pkg{i}/lib.go" for i in range(60)]
    yield case(["find", ".", "-name", "lib.go"], 0, lines, ["./vendor/pkg0/lib.go", "./vendor/pkg59/lib.go"])
    yield case(["find", ".", "-name", "*.missing"], 0, [], [])


def install_pip_cases():
    lines, facts = [], []
    for i in range(1, 100):
        lines += [f"Collecting package-{i:03d}", f"  Downloading package_{i:03d}-1.0.tar.gz"]
        facts.append(f"package-{i:03d}")
    lines.append("Successfully installed package-001")
    yield case(["pip", "install", "-r", "requirements.txt"], 0, lines, facts[:5] + ["Successfully installed package-001"])

    lines = [
        "Collecting requests", "  Downloading requests-2.32.0.tar.gz",
        "Collecting urllib3", "Successfully installed requests-2.32.0 urllib3-2.2.0",
    ]
    yield case(["pip", "install", "requests"], 0, lines, ["requests-2.32.0", "urllib3-2.2.0"])

    lines = [
        "Collecting missingpkg",
        "ERROR: Could not find a version that satisfies the requirement missingpkg (from versions: none)",
        "ERROR: No matching distribution found for missingpkg",
    ]
    yield case(["pip", "install", "missingpkg"], 1, lines, [
        "Could not find a version that satisfies the requirement missingpkg", "No matching distribution found for missingpkg",
    ])

    lines = ["Requirement already satisfied: typing-extensions in /w/.venv/lib/python3.12/site-packages (4.12.0)"]
    yield case(["pip", "install", "typing-extensions"], 0, lines, ["Requirement already satisfied: typing-extensions"])


def install_npm_cases():
    lines = []
    for i in range(1, 80):
        lines.append(f"npm http fetch GET 200 https://registry.npmjs.org/pkg-{i:03d} 4{i % 9}ms")
    lines += [
        "npm verbose cwd /w/shop",
        "npm warn deprecated pkg-001@1.0.0: use pkg-002",
        "added 3 packages, and audited 4 packages in 1s",
    ]
    yield case(["npm", "install"], 0, lines, ["npm warn deprecated pkg-001@1.0.0: use pkg-002", "added 3 packages, and audited 4 packages in 1s"])

    lines = ["npm http fetch GET 200 https://registry.npmjs.org/a 10ms", "npm info using npm@10.0.0", "added 1 package in 1s"]
    yield case(["npm", "install"], 0, lines, ["added 1 package in 1s"])

    lines = [
        "npm http fetch GET 404 https://registry.npmjs.org/not-real 20ms",
        "npm error code E404",
        "npm error 404 Not Found - GET https://registry.npmjs.org/not-real - Not found",
        "npm error A complete log of this run can be found in: /home/dev/.npm/_logs/2026-12-30T09_00_00_000Z-debug-0.log",
    ]
    yield case(["npm", "install", "not-real"], 1, lines, [
        "npm error code E404", "npm error 404 Not Found", "npm error A complete log of this run can be found in",
    ])

    lines = ["up to date, audited 80 packages in 1s", "found 0 vulnerabilities"]
    yield case(["npm", "install"], 0, lines, ["up to date, audited 80 packages in 1s", "found 0 vulnerabilities"])


def pip_list_cases():
    header = ["Package                       Version", "----------------------------- -------------------------------"]
    lines = header + [f"package-{i:03d}                  1.0.{i % 10}" for i in range(200)]
    yield case(["pip", "list"], 0, lines, ["package-000", "1.0.0", "package-199", "1.0.9"])
    lines = header + ["absl-py                       2.5.1", "airdrop-ng                    1.1", "alabaster                     1.0.0"]
    yield case(["pip", "list"], 0, lines, ["absl-py", "2.5.1", "airdrop-ng", "1.1", "alabaster"])
    lines = ["WARNING: Ignoring invalid distribution -yaml (/w/.venv/lib/python3.12/site-packages)"] + header + ["pyyaml                        6.0.1"]
    yield case(["pip", "list"], 0, lines, ["WARNING: Ignoring invalid distribution -yaml", "pyyaml", "6.0.1"])
    yield case(["pip", "list"], 0, header + ["pip                           24.0"], ["pip", "24.0"])


def docker_ps_cases():
    head = "CONTAINER ID   IMAGE                  COMMAND                  CREATED         STATUS         PORTS     NAMES"
    lines = [head]
    for i in range(1, 150):
        lines.append(f"{0xaaaaaaaaaaa0 + i:012x}   shop/service-{i:03d}      \"python app.py\"          3 days ago      Up 3 days                svc-{i:03d}")
    yield case(["docker", "ps"], 0, lines, [
        "shop/service-001", "svc-001", "Up 3 days", "svc-149",
    ])
    lines = [head, "aaaaaaaaaaa1   redis:7                \"redis-server\"           2 weeks ago     Up 2 weeks               cache"]
    yield case(["docker", "ps"], 0, lines, ["redis:7", "cache", "Up 2 weeks"])
    yield case(["docker", "ps"], 0, [head], [])
    lines = [head] + [
        f"{0xbbbbbbbbbbb0 + i:012x}   api/worker-{i}         \"./worker\"               {i} hours ago     Exited (1) {i} hours ago   worker-{i}"
        for i in range(1, 8)
    ]
    yield case(["docker", "ps", "-a"], 0, lines, ["api/worker-1", "Exited (1)", "worker-7"])


def describe_cases():
    lines = [
        "Name:             shop-api-7d9f8c6b5-x2abc",
        "Namespace:        shop",
        "Priority:         0",
        "Node:             node-3.internal/10.0.0.13",
        "Start Time:       Wed, 24 Dec 2026 01:12:03 +0600",
        "Labels:           app=shop-api",
        "Status:           Running",
        "IP:               10.244.1.17",
        "Containers:",
        "  api:",
        "    Image:          registry.local/shop-api:1.4.2",
        "    State:          Running",
        "    Ready:          True",
        "Conditions:",
        "  Type              Status",
        "  Initialized       True",
        "  Ready             True",
        "  ContainersReady   True",
        "  PodScheduled      True",
        "Events:",
        "  Type     Reason     Age   From      Message",
        "  ----     ------     ----  ----      -------",
        "  Warning  Unhealthy  4m    kubelet   Readiness probe failed: HTTP 503",
        "  Normal   Pulled     9m    kubelet   Successfully pulled image",
    ]
    yield case(["kubectl", "describe", "pod", "shop-api-7d9f8c6b5-x2abc"], 0, lines, [
        "shop-api-7d9f8c6b5-x2abc", "Status:           Running", "registry.local/shop-api:1.4.2",
        "Readiness probe failed: HTTP 503",
    ])
    lines = [
        "Name:             cache-0",
        "Namespace:        shop",
        "Status:           CrashLoopBackOff",
        "Events:",
        "  Warning  BackOff  1m  kubelet  Back-off restarting failed container",
    ]
    yield case(["kubectl", "describe", "pod", "cache-0"], 0, lines, ["cache-0", "CrashLoopBackOff", "Back-off restarting failed container"])
    lines = ["Name:             batch-worker", "Status:           Completed", "Node:             node-2"]
    yield case(["kubectl", "describe", "pod", "batch-worker"], 0, lines, ["batch-worker", "Completed", "node-2"])
    lines = ["Name:             web-1", "Status:           Pending", "Events:", "  Warning  FailedScheduling  docker daemon not ready"]
    yield case(["kubectl", "describe", "pod", "web-1"], 0, lines, ["web-1", "Pending", "FailedScheduling", "docker daemon not ready"])


def terraform_cases():
    lines = ["Acquiring state lock. This may take a few moments..."]
    for i in range(1, 60):
        lines += [f"Refreshing state... [id=i-0abc{i:04d}def]", "", f"  # aws_instance.web{i} is unchanged", ""]
    lines += [
        "  # aws_instance.new-api will be created",
        "  + resource \"aws_instance\" \"new-api\" {",
        "      + instance_type = \"t3.small\"",
        "    }",
        "",
        "Plan: 1 to add, 0 to change, 1 to destroy.",
    ]
    yield case(["terraform", "plan"], 0, lines, [
        "aws_instance.web1",
        "i-0abc0001def", "aws_instance.new-api", "t3.small", "Plan: 1 to add, 0 to change, 1 to destroy.",
    ])
    lines = ["Refreshing state... [id=i-0abc0001def]", "  # aws_instance.web1 must be replaced", "Plan: 1 to add, 0 to change, 1 to destroy."]
    yield case(["terraform", "plan"], 0, lines, ["aws_instance.web1", "must be replaced", "Plan: 1 to add"])
    yield case(["terraform", "plan"], 0, ["No changes. Your infrastructure matches the configuration."], ["No changes."])
    lines = ["Refreshing state... [id=vpc-1234]", "  # aws_vpc.main is unchanged", "  # aws_subnet.private will be destroyed", "Plan: 0 to add, 0 to change, 1 to destroy."]
    yield case(["terraform", "plan"], 0, lines, ["vpc-1234", "aws_subnet.private will be destroyed", "Plan: 0 to add, 0 to change, 1 to destroy."])


def migration_cases():
    lines = [f"== {20260000 + i} AddColumn{i}: migrated (0.01{i % 10}s)" for i in range(300)]
    lines += [
        "== 20260300 BackfillTotals: migrating",
        "StandardError: column orders.total_cents does not exist",
        "/srv/db/migrate/20260300_backfill_totals.rb:14:in 'up'",
    ]
    yield case(["rails", "db:migrate"], 1, lines, [
        "20260300 BackfillTotals", "column orders.total_cents does not exist", "20260300_backfill_totals.rb:14",
    ])
    lines = [f"== {20260400 + i} CreateTable{i}: migrated (0.00{i % 9}s)" for i in range(3)]
    yield case(["rails", "db:migrate"], 0, lines, ["CreateTable0", "CreateTable2"])
    lines = ["Successfully validated 150 migrations"]
    lines += [f"Migrating schema to version {i} - change {i}" for i in range(1, 151)]
    lines += ["Successfully applied 150 migrations"]
    yield case(["flyway", "migrate"], 0, lines, ["Successfully validated 150 migrations", "Successfully applied 150 migrations"])
    lines = [
        "Migrating schema 'shop' to version 42 - drop legacy flag",
        "WARNING: Migration 42 is irreversible: it drops column legacy_flag",
        "Successfully applied 42 migrations",
    ]
    yield case(["flyway", "migrate"], 0, lines, ["version 42", "drops column legacy_flag", "Successfully applied 42 migrations"])


def bug_diagnosis_cases():
    lines = [f"tests/test_orders.py::test_line_{i} PASSED" for i in range(40)]
    lines += [
        "tests/test_checkout.py::test_total FAILED",
        "___________________________________ test_total ___________________________________",
        "    def test_total():",
        "        subtotal = price * count",
        ">       assert subtotal == 200",
        "E       assert 199 == 200",
        "tests/test_checkout.py:88: AssertionError",
        "_____________________________ test_tax_rate _____________________________________",
        "    def test_tax_rate():",
        ">       rate = rates[region]",
        "E       KeyError: 'EU'",
        "tests/test_tax.py:41: KeyError",
        "=========================== short test summary info ============================",
        "FAILED tests/test_checkout.py::test_total - assert 199 == 200",
        "FAILED tests/test_tax.py::test_tax_rate - KeyError: 'EU'",
        "========================= 2 failed, 40 passed in 0.52s =========================",
    ]
    yield case(["pytest", "-v"], 1, lines, [
        "test_total", "assert 199 == 200", "test_tax_rate", "KeyError: 'EU'",
        "2 failed, 40 passed",
    ])

    lines = [f"test_order_{i} (tests.test_orders.Orders) ... ok" for i in range(30)]
    lines += [
        "test_refund (tests.test_billing.Billing) ... FAIL",
        "======================================================================",
        "FAIL: test_refund (tests.test_billing.Billing)",
        "----------------------------------------------------------------------",
        "Traceback (most recent call last):",
        '  File "tests/test_billing.py", line 77, in test_refund',
        "    refund = calculator.refund(order)",
        "  File \"app/calculator.py\", line 41, in refund",
        "    raise ValueError('negative refund')",
        "ValueError: negative refund",
        "----------------------------------------------------------------------",
        "Ran 31 tests in 0.08s",
        "FAILED (failures=1)",
    ]
    yield case(["python3", "-m", "unittest", "-v", "tests.test_billing"], 1, lines, [
        "test_refund", "negative refund", "tests/test_billing.py", "FAILED (failures=1)",
    ])

    lines = [f"PASS src/cart/case{i}.test.js" for i in range(30)]
    lines += [
        "FAIL src/checkout/rounding.test.js",
        "  ● rounding › keeps cents exact",
        "    expect(received).toBe(expected)",
        "    Expected: 1000",
        "    Received: 999",
        "      at Object.toBe (src/checkout/rounding.test.js:44:19)",
        "Test Suites: 1 failed, 30 passed, 31 total",
        "Tests:       1 failed, 120 passed, 121 total",
    ]
    yield case(["npm", "test"], 1, lines, [
        "keeps cents exact", "Expected: 1000", "Received: 999",
        "src/checkout/rounding.test.js:44:19", "1 failed, 120 passed, 121 total",
    ])

    lines = [f"src/core/module{i}.py:12: note: Revealed type is 'builtins.str'" for i in range(80)]
    lines += [
        "src/core/parser.py:88: error: Incompatible return value type (got 'str', expected 'int')  [return-value]",
        "src/core/parser.py:91: error: Argument 1 to 'parse' has incompatible type 'int'; expected 'str'  [arg-type]",
        "Found 2 errors in 1 file (checked 81 source files)",
    ]
    yield case(["mypy", "src"], 1, lines, [
        near(1, "src/core/parser.py:88", "Incompatible return value type"),
        near(1, "src/core/parser.py:91", "has incompatible type"),
        "Found 2 errors in 1 file",
    ])


def multi_file_change_cases():
    lines, facts = [], []
    for i in range(6):
        ctx = [f"    line_{i}_{j} = {i * 10 + j}" for j in range(12)]
        old, new = f"    total_{i} = subtotal + tax", f"    total_{i} = subtotal + tax + fee"
        lines += diff_hunk(f"app/order{i}.py", 20 + i * 5, ctx, [old], [new])
        facts += [f"app/order{i}.py", "-" + old, "+" + new]
    yield case(["git", "diff"], 0, lines, facts)

    lines = [
        "diff --git a/config/app.ini b/config/app.ini",
        "--- a/config/app.ini",
        "+++ b/config/app.ini",
        "@@ -1,4 +1,4 @@",
        " mode=prod",
        "-retries=2",
        "+retries=5",
        " timeout=30",
        "diff --git a/docs/obsolete.md b/docs/obsolete.md",
        "deleted file mode 100644",
        "--- a/docs/obsolete.md",
        "+++ /dev/null",
        "@@ -1,3 +0,0 @@",
        "-# Old guide",
        "-",
        "-Use the old flag.",
    ]
    yield case(["git", "diff"], 0, lines, [
        "config/app.ini", "+retries=5", "deleted file mode 100644",
        "docs/obsolete.md", "-# Old guide", "-Use the old flag.",
    ])

    lines = ["On branch refactor/split-parser"]
    lines += [f"\tmodified:   src/parser/part{i}.go" for i in range(25)]
    lines += ["\tdeleted:    src/parser/legacy.go", "\tnew file:   src/parser/core.go", "Untracked files:", "\tsrc/parser/notes.md"]
    yield case(["git", "status"], 0, lines, [
        "On branch refactor/split-parser", "modified:   src/parser/part0.go",
        "deleted:    src/parser/legacy.go", "new file:   src/parser/core.go", "src/parser/notes.md",
    ])

    lines = []
    for i in range(20):
        path = f"internal/service/handler{i}.go"
        lines += [
            f"{path}:10:func handle{i}() {{ return parsePayload(body) }}",
            f"{path}:42:func check{i}() {{ parsePayload(headers) }}",
        ]
    facts = [near(2, f"handler{i}.go", "parsePayload(headers)") for i in (0, 10, 19)]
    yield case(["grep", "-rn", "parsePayload", "internal"], 0, lines, facts)


def infrastructure_cases():
    lines = ["Acquiring state lock. This may take a few moments..."]
    for i in range(1, 45):
        lines += [f"Refreshing state... [id=i-0def{i:04d}abc]", "", f"  # aws_instance.app{i} is unchanged", ""]
    lines += [
        "  # aws_instance.gateway will be created",
        '  + resource "aws_instance" "gateway" {',
        '      + instance_type = "t3.medium"',
        '      + ami           = "ami-01234567"',
        "    }",
        "  # aws_security_group.api will be updated in-place",
        "  ~ resource \"aws_security_group\" \"api\" {",
        "      ~ description = \"api\" -> \"api vpc\"",
        "    }",
        "  # aws_eip.old will be destroyed",
        "  - resource \"aws_eip\" \"old\" {}",
        "Plan: 1 to add, 1 to change, 1 to destroy.",
    ]
    yield case(["terraform", "plan"], 0, lines, [
        "aws_instance.app1", "i-0def0001abc", "aws_instance.gateway",
        "aws_security_group.api", "api vpc", "aws_eip.old",
        "Plan: 1 to add, 1 to change, 1 to destroy.",
    ])

    lines = ["Refreshing state... [id=sg-9f8e7d]", "  # aws_instance.db must be replaced", "-/+ resource \"aws_instance\" \"db\" {}", "Plan: 1 to add, 0 to change, 1 to destroy."]
    yield case(["terraform", "plan"], 0, lines, [
        "sg-9f8e7d", "aws_instance.db", "must be replaced", "Plan: 1 to add, 0 to change, 1 to destroy.",
    ])

    lines = [
        "Name:             worker-5d6c7b8f9-abcde",
        "Namespace:        batch",
        "Status:           Running",
        "Containers:",
        "  worker:",
        "    Image:          registry.local/worker:2.1.0",
        "    Ready:          True",
        "    Restart Count:  4",
        "Events:",
        "  Type     Reason     Age   From      Message",
        "  Warning  BackOff    2m    kubelet   Back-off restarting failed container",
        "  Warning  Unhealthy  30s   kubelet   Readiness probe failed: connection refused",
        "  Normal   Pulled     12m   kubelet   Successfully pulled image",
    ]
    yield case(["kubectl", "describe", "pod", "worker-5d6c7b8f9-abcde"], 0, lines, [
        "worker-5d6c7b8f9-abcde", "registry.local/worker:2.1.0", "Restart Count:  4",
        "Back-off restarting failed container", "Readiness probe failed: connection refused",
    ])

    head = "CONTAINER ID   IMAGE                  COMMAND                  CREATED         STATUS         PORTS     NAMES"
    lines = [head]
    for i in range(1, 40):
        lines.append(f"{0xcccccccccccc + i:012x}   infra/worker-{i:03d}      \"./worker\"               3 days ago      Up 3 days                infra-{i:03d}")
    yield case(["docker", "ps"], 0, lines, [
        "infra/worker-001", "infra-001", "Up 3 days", "infra-039",
    ])


def families():
    return [
        ("types", types_cases),
        ("lint", lint_cases),
        ("build-tsc", tsc_cases),
        ("build-gcc", gcc_cases),
        ("build-cargo", cargo_build_cases),
        ("build-make", make_cases),
        ("build-go", go_build_cases),
        ("build-maven", maven_cases),
        ("build-gradle", gradle_cases),
        ("test-go", go_test_cases),
        ("test-pytest", pytest_cases),
        ("test-cargo", cargo_test_cases),
        ("test-npm", npm_test_cases),
        ("test-unittest", unittest_cases),
        ("logs", log_cases),
        ("diff", diff_cases),
        ("status", status_cases),
        ("log", log_cases_git),
        ("search", grep_cases),
        ("tree", tree_cases),
        ("find", find_cases),
        ("install-pip", install_pip_cases),
        ("install-npm", install_npm_cases),
        ("pip-list", pip_list_cases),
        ("docker-ps", docker_ps_cases),
        ("describe", describe_cases),
        ("terraform", terraform_cases),
        ("migrations", migration_cases),
    ]


def cases():
    for family, make in families():
        for n, (argv, code, lines, facts) in enumerate(make()):
            yield {
                "name": f"{family}-{n}",
                "family": family,
                "argv": argv,
                "exit": code,
                "raw": "".join(line + "\n" for line in lines),
                "facts": facts,
            }


if __name__ == "__main__":
    rows = evaluate(list(cases()))
    print(json.dumps({"totals": totals(rows), "rows": rows}, indent=1))
