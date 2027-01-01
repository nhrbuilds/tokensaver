package analyze

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// goStream builds a go test -json stream one event at a time.
type goStream struct{ b strings.Builder }

func (g *goStream) add(action, pkg, test, output string) {
	line, _ := json.Marshal(event{Action: action, Package: pkg, Test: test, Output: output})
	g.b.Write(line)
	g.b.WriteByte('\n')
}

func (g *goStream) test(pkg, name, verdict string, logs ...string) {
	g.add("run", pkg, name, "")
	g.add("output", pkg, name, "=== RUN   "+name+"\n")
	for _, l := range logs {
		g.add("output", pkg, name, "    "+l+"\n")
	}
	g.add("output", pkg, name, "--- "+strings.ToUpper(verdict)+": "+name+" (0.00s)\n")
	g.add(verdict, pkg, name, "")
}

func (g *goStream) end(pkg, action string, lines ...string) {
	for _, l := range lines {
		g.add("output", pkg, "", l+"\n")
	}
	g.add(action, pkg, "", "")
}

func (g *goStream) view() Result { return reduceGoTestJSON([]byte(g.b.String())) }

// inOrder requires each part to appear after the one before it.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(text[at:], p)
		if i < 0 {
			t.Fatalf("missing or out of order %q:\n%s", p, text)
		}
		at += i + len(p)
	}
}

func TestGoTestShowsSkipNameAndReason(t *testing.T) {
	for _, verdict := range []string{"pass", "fail"} {
		var g goStream
		g.test("depot/stock", "TestLocal", verdict, "stock_test.go:8: checked")
		g.test("depot/stock", "TestRemote", "skip", "stock_test.go:14: no network", "set DEPOT_URL to run")
		g.end("depot/stock", verdict, strings.ToUpper(verdict))
		inOrder(t, g.view().Text, "stock_test.go:14: no network", "set DEPOT_URL to run", "--- SKIP: TestRemote")
	}
}

func TestGoTestPackageVerdictFollowsResults(t *testing.T) {
	var g goStream
	g.test("depot/stock", "TestCount", "fail", "stock_test.go:9: got 1")
	g.test("depot/stock", "TestRemote", "skip", "stock_test.go:14: no network")
	g.end("depot/stock", "fail", "FAIL", "exit status 1", "FAIL\tdepot/stock\t0.101s")
	g.test("depot/price", "TestRound", "fail", "price_test.go:5: got 2")
	g.end("depot/price", "fail", "FAIL", "FAIL\tdepot/price\t0.202s")
	inOrder(t, g.view().Text,
		"stock_test.go:9: got 1", "--- SKIP: TestRemote", "FAIL\n", "exit status 1", "FAIL\tdepot/stock",
		"price_test.go:5: got 2", "FAIL\tdepot/price")
}

func TestGoTestCountsDroppedPassingLogs(t *testing.T) {
	var g goStream
	g.test("depot/stock", "TestA", "pass", "loaded 4 rows from the stock table", "closed the database handle")
	g.test("depot/stock", "TestB", "pass", "error: retrying")
	g.end("depot/stock", "pass", "PASS", "ok  \tdepot/stock\t0.1s")
	text := g.view().Text
	inOrder(t, text, "stock [2 passing-test log lines omitted]", "error: retrying")
}

// Failure output, build errors, panics, unreported tests and coverage.
func TestGoTestKeepsOtherEvidence(t *testing.T) {
	var g goStream
	g.test("depot/a", "TestBad", "fail", "a_test.go:3: wrong total")
	g.end("depot/a", "fail", "coverage: 41.0% of statements", "FAIL", "FAIL\tdepot/a\t0.1s")
	line, _ := json.Marshal(event{Action: "build-output", ImportPath: "depot/b", Output: "b/x.go:4:2: undefined: limit\n"})
	g.b.Write(append(line, '\n'))
	g.b.WriteString(`{"Action":"build-fail","ImportPath":"depot/b"}` + "\n")
	g.add("run", "depot/c", "TestHang", "")
	g.add("output", "depot/c", "TestHang", "=== RUN   TestHang\n")
	g.add("output", "depot/c", "TestHang", "    waiting for lock\n")
	g.end("depot/c", "fail", "panic: test timed out after 1s", "FAIL\tdepot/c\t1.0s")
	g.test("depot/d", "TestOk", "pass")
	g.end("depot/d", "pass", "coverage: 77.5% of statements", "ok  \tdepot/d\t0.1s")
	res := g.view()
	wantAll(t, res.Text, "a_test.go:3: wrong total", "[FAIL] TestBad", "coverage: 41.0%",
		"b/x.go:4:2: undefined: limit", "[build failed]", "panic: test timed out after 1s",
		"[?] TestHang", "waiting for lock", "d coverage: 77.5%", "FAIL\tdepot/c")
	if res.Clean {
		t.Fatalf("failed run reads as clean:\n%s", res.Text)
	}
}

// A package that failed without a failing test must still be marked.
func TestGoTestMarksFailureWithOnlySkips(t *testing.T) {
	var g goStream
	g.test("depot/e", "TestOff", "skip", "e_test.go:2: off")
	g.end("depot/e", "fail", "exit status 3", "FAIL\tdepot/e\t0.1s")
	res := g.view()
	wantAll(t, res.Text, "e [FAIL]", "exit status 3", "FAIL\tdepot/e")
	if res.Clean {
		t.Fatalf("failed run reads as clean:\n%s", res.Text)
	}
}

// Validates: Requirements 2.2, 2.3, 3.2
func TestGoTestSkipsAndOrderProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(22))
	for round := range 500 {
		var g goStream
		type pkgFacts struct {
			verdict string
			facts   []string
		}
		var pkgs []pkgFacts
		for p := range 1 + rng.Intn(3) {
			pkg := fmt.Sprintf("depot/p%d", p)
			var facts []string
			verdict := "pass"
			for n := range 1 + rng.Intn(6) {
				name := fmt.Sprintf("TestP%dN%d", p, n)
				note := fmt.Sprintf("x_test.go:%d: note %s.", rng.Intn(400)+1, name)
				switch rng.Intn(3) {
				case 0:
					g.test(pkg, name, "pass")
				case 1:
					verdict = "fail"
					g.test(pkg, name, "fail", note)
					facts = append(facts, note, "[FAIL] "+name)
				default:
					logs := []string{note}
					for k := range rng.Intn(3) {
						logs = append(logs, fmt.Sprintf("more %d for %s.", k, name))
					}
					g.test(pkg, name, "skip", logs...)
					facts = append(facts, logs...)
					facts = append(facts, "--- SKIP: "+name+" ")
				}
			}
			if verdict == "fail" {
				g.end(pkg, "fail", "FAIL", "FAIL\t"+pkg+"\t0.1s")
			} else {
				g.end(pkg, "pass", "PASS", "ok  \t"+pkg+"\t0.1s")
			}
			pkgs = append(pkgs, pkgFacts{verdict, facts})
		}
		text := g.view().Text
		for p, facts := range pkgs {
			end := strings.Index(text, fmt.Sprintf("FAIL\tdepot/p%d\t", p))
			if (end >= 0) != (facts.verdict == "fail") {
				t.Fatalf("round %d: package %d verdict line:\n%s", round, p, text)
			}
			for _, fact := range facts.facts {
				i := strings.Index(text, fact)
				if i < 0 || end >= 0 && i > end {
					t.Fatalf("round %d: %q missing or after its package verdict:\n%s", round, fact, text)
				}
			}
		}
	}
}

func TestCargoTestKeepsIgnoredNames(t *testing.T) {
	for _, verdict := range []string{"ok", "FAILED"} {
		res := reduceCargoTest([]byte("running 2 tests\ntest net::remote ... ignored, needs a server\n" +
			"test net::local ... ok\n\ntest result: " + verdict + ". 1 passed; 0 failed; 1 ignored\n"))
		wantAll(t, res.Text, "test net::remote ... ignored, needs a server")
	}
}

func TestOtherRunnersKeepSkips(t *testing.T) {
	cases := []struct {
		name   string
		reduce Reducer
		raw    string
		want   []string
	}{
		{"mocha", reduceMocha, "  cart\n    ✔ adds\n    - ships abroad\n\n  1 passing\n  1 pending\n",
			[]string{"- ships abroad"}},
		{"jest", reduceJestJSON, `{"numTotalTests":2,"numPassedTests":1,"numPendingTests":1,"testResults":[{"name":"cart.test.js","status":"passed","assertionResults":[{"status":"passed","fullName":"cart adds"},{"status":"pending","fullName":"cart ships abroad"}]}]}`,
			[]string{"cart.test.js", "cart ships abroad"}},
		{"gradle", reduceGradle, "CartTest > shipsAbroad SKIPPED\n\n3 tests completed, 1 failed, 1 skipped\n\n* What went wrong:\nExecution failed for task ':test'.\n",
			[]string{"CartTest > shipsAbroad SKIPPED", "1 skipped"}},
		{"maven", reduceMaven, "[WARNING] Tests run: 3, Failures: 1, Errors: 0, Skipped: 1\n[ERROR] There are test failures.\n",
			[]string{"Skipped: 1"}},
		{"dotnet trx", reduceDotnetTRX, `<TestRun><Results><UnitTestResult testName="Cart.ShipsAbroad" outcome="NotExecuted"><Output><ErrorInfo><Message>no carrier</Message></ErrorInfo></Output></UnitTestResult></Results><ResultSummary><Counters total="1"/></ResultSummary></TestRun>`,
			[]string{"Cart.ShipsAbroad", "no carrier"}},
		{"dotnet console", reduceDotnetConsole, "  Skipped Cart.ShipsAbroad [1 ms]\n  Error Message:\n   no carrier\nPassed!  - Failed:     0, Passed:     2, Skipped:     1, Total:     3\n",
			[]string{"Cart.ShipsAbroad", "no carrier", "Skipped:     1"}},
		{"phpunit", reducePhpunitXML, `<testsuites><testsuite><testcase name="testShipsAbroad" classname="CartTest" file="/app/CartTest.php" line="12"><skipped message="no carrier"/></testcase><testcase name="testAdds"/></testsuite></testsuites>`,
			[]string{"CartTest::testShipsAbroad", "/app/CartTest.php:12", "no carrier"}},
		{"rspec", reduceRspecJSON, `{"summary":{"example_count":2,"pending_count":1},"examples":[{"full_description":"Cart ships abroad","status":"pending","file_path":"./spec/cart_spec.rb","line_number":7,"pending_message":"no carrier"}]}`,
			[]string{"Cart ships abroad", "./spec/cart_spec.rb:7", "no carrier"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantAll(t, c.reduce([]byte(c.raw)).Text, c.want...) })
	}
}
