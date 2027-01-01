package analyze

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func reducedText(t *testing.T, name, raw string) string {
	t.Helper()
	res := ReduceForTest(name, []byte(raw))
	if res.Text == "" {
		return raw
	}
	return res.Text
}

func wantKept(t *testing.T, view string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(view, n) {
			t.Errorf("view lost %q:\n%s", n, view)
		}
	}
}

func cargoError(file string, row int, source string) string {
	return fmt.Sprintf("error[E0425]: cannot find value `rate` in this scope\n"+
		"  --> %s:%d:11\n   |\n%d | %s\n   |           ^^^^ not found in this scope\n\n", file, row, row, source)
}

func TestCargoKeepsSourceExcerpts(t *testing.T) {
	raw := cargoError("src/a.rs", 40, "    apply(rate);") + cargoError("src/b.rs", 53, "    settle(rate);")
	view := reducedText(t, "cargo-build", raw)
	wantKept(t, view, "40 |     apply(rate);", "53 |     settle(rate);")

	folded := cargoError("src/a.rs", 40, "    apply(rate);") + cargoError("src/b.rs", 53, "    apply(rate);")
	view = reducedText(t, "cargo-build", folded)
	wantKept(t, view, "@ |     apply(rate);", "--> src/a.rs:40:11", "--> src/b.rs:53:11", "(×2)")
	if strings.Count(view, "apply(rate)") != 1 {
		t.Errorf("shared excerpt not written once:\n%s", view)
	}
}

func TestCargoCountsOmittedWarningExcerpts(t *testing.T) {
	var b strings.Builder
	for i := range 6 {
		fmt.Fprintf(&b, "warning: unused variable\n  --> src/w.rs:%d:9\n   |\n%d |     let v%d = 1;\n   |         ^^\n\n", 10+i, 10+i, i)
	}
	wantKept(t, reducedText(t, "cargo-build", b.String()), "+3 more", "[6 source excerpts omitted]")
}

// Passes before and after the excerpt change.
func TestCargoExcerptPreservation(t *testing.T) {
	var b strings.Builder
	b.WriteString("   Compiling fees v0.1.0\n")
	b.WriteString(cargoError("src/a.rs", 40, "    apply(rate);"))
	for i := range 5 {
		fmt.Fprintf(&b, "warning: unused import\n  --> src/w.rs:%d:5\n\n", i+1)
	}
	b.WriteString("error: could not compile `fees` (lib) due to 1 previous error\n")
	wantKept(t, reducedText(t, "cargo-build", b.String()),
		"error[E0425]: cannot find value `rate` in this scope", "--> src/a.rs:40:11",
		"not found in this scope", "(×5)", "+2 more", "could not compile `fees`")
	if r := ReduceForTest("cargo-build", []byte("nothing to see\n")); r.Text != "" {
		t.Errorf("unrecognized output claimed: %q", r.Text)
	}
}

func TestCompilersKeepSourceExcerpts(t *testing.T) {
	for _, c := range []struct {
		name, reducer, raw string
		want               []string
	}{
		{"gcc", "cc", "a.c:6:12: error: bad assignment\n    6 |     c.mode = \"x\";\n      |            ^\n",
			[]string{`6 |     c.mode = "x";`}},
		{"gcc identical", "cc", "a.c:6:5: error: boom\n    6 |     go();\n      |     ^\na.c:7:5: error: boom\n    7 |     go();\n      |     ^\n",
			[]string{"@ |     go();", "(×2)"}},
		{"gcc differing", "cc", "a.c:6:5: error: boom\n    6 |     one();\n      |     ^\na.c:7:5: error: boom\n    7 |     two();\n      |     ^\n",
			[]string{"6 |     one();", "7 |     two();", "(×2)"}},
		{"gcc warnings", "cc", "a.c:6:5: warning: meh\n    6 |     one();\n      |     ^\na.c:7:5: warning: meh\n    7 |     two();\n      |     ^\n",
			[]string{"[2 source excerpts omitted]", "(×2)"}},
		{"make", "make", "a.c:6:12: error: bad assignment\n    6 |     c.mode = \"x\";\n      |            ^\nmake: *** [a.o] Error 1\n",
			[]string{`6 |     c.mode = "x";`, "Error 1"}},
		{"gradle", "gradle", "* What went wrong:\n  /src/App.java:3: error: incompatible types\n          int x = \"no\";\n                  ^\n  1 error\n",
			[]string{`int x = "no";`}},
		{"swift", "swift", "/s/main.swift:5:12: error: bad return\n 4 | func f() -> Int {\n 5 |     return \"no\"\n   |            `- error: bad return\n",
			[]string{`5 |     return "no"`, "4 | func f() -> Int {"}},
		{"rubocop", "rubocop", "Offenses:\nf.rb:5:3: W: Lint/Useless: Useless assignment.\n  unused = 5\n  ^^^^^^\n1 file inspected, 1 offense detected\n",
			[]string{"unused = 5", "1 file inspected"}},
		{"mypy", "mypy", "a.py:3: error: Bad type  [arg-type]\n    charge(\"five\")\n           ^~~~~~\nFound 1 error in 1 file (checked 1 source file)\n",
			[]string{`charge("five")`}},
		{"tsc", "tsc", "src/a.ts:12:7 - error TS2322: Not assignable.\n\n12 const bad: number = s;\n         ~~~\n\nFound 1 error in src/a.ts:12\n",
			[]string{"const bad: number = s;", "Found 1 error"}},
		{"bandit", "bandit", ">> Issue: [B602:shell] shell=True\n   Severity: High   Confidence: High\n   Location: ./app.py:6:4\n5\tdef run(cmd):\n6\t    subprocess.call(cmd, shell=True)\n",
			[]string{"5 | def run(cmd):", "6 |     subprocess.call(cmd, shell=True)"}},
		{"jest", "npm-test", "FAIL src/a.test.js\n  ● adds\n\n    > 2 |   const x = ;\n        |             ^\n\nTest Suites: 1 failed, 1 total\n",
			[]string{"> 2 |   const x = ;"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantKept(t, reducedText(t, c.reducer, c.raw), c.want...)
		})
	}
}

func TestGradleKeepsFailedTests(t *testing.T) {
	raw := "> Task :test FAILED\n\nCartTest > totals() FAILED\n    java.lang.AssertionError: expected 5 but was 4\n        at CartTest.totals(CartTest.java:12)\n\n" +
		"3 tests completed, 1 failed\n\n* What went wrong:\nExecution failed for task ':test'.\n"
	wantKept(t, reducedText(t, "gradle", raw), "CartTest > totals() FAILED",
		"java.lang.AssertionError: expected 5 but was 4", "at CartTest.totals(CartTest.java:12)")
}

func TestDockerViewNeedsAThirdSaved(t *testing.T) {
	var b strings.Builder
	b.WriteString("CONTAINER ID  IMAGE  COMMAND  CREATED  STATUS  NAMES\n")
	for i := range 8 {
		fmt.Fprintf(&b, "abc00000000%d  registry.local/team/service-%d:2.%d  \"/bin/run --shard=%d\"  %d hours ago  Up %d hours  service-%d\n", i, i, i, i, i+2, i+1, i)
	}
	if r := ReduceForTest("docker-ps", []byte(b.String())); r.Text != "" && len(r.Text) > b.Len()*2/3 {
		t.Errorf("view saves under a third: %d of %d bytes", len(r.Text), b.Len())
	}
}

// Property 4: source excerpts survive. Every echoed source line comes back
// with its line number, or a folded warning counts it in place.
//
// **Validates: Requirements 2.5, 2.7**
func TestPropertySourceExcerptsSurvive(t *testing.T) {
	rng := rand.New(rand.NewPCG(4, 25))
	location := regexp.MustCompile(`(?:--> \S+?:(\d+):\d+|a\.c:([\d-]+)(?::\d+)?: )`)
	numbered := regexp.MustCompile(`^\s*(\d+) \|(.*)$`)
	shared := regexp.MustCompile(`^\s*@ \|(.*)$`)
	marker := regexp.MustCompile(`\[(\d+) source excerpts omitted\]`)
	for iteration := range 500 {
		cargo := iteration%2 == 0
		level := []string{"error", "warning"}[rng.IntN(2)]
		reducer := "cc"
		if cargo {
			reducer = "cargo-build"
		}
		var raw strings.Builder
		var want []string
		row := 1
		count := 1 + rng.IntN(6)
		same := rng.IntN(2) == 0
		for i := range count {
			row += 1 + rng.IntN(20)
			source := "    call(x);"
			if !same {
				source = fmt.Sprintf("    call_%d(x);", rng.IntN(3))
			}
			want = append(want, fmt.Sprintf("%d|%s", row, " "+source))
			if cargo {
				fmt.Fprintf(&raw, "%s: odd value\n  --> src/f%d.rs:%d:5\n   |\n%d | %s\n   |     ^^^^\n\n", level, i, row, row, source)
			} else {
				fmt.Fprintf(&raw, "a.c:%d:5: %s: odd value\n %d | %s\n    |     ^~~~\n", row, level, row, source)
			}
		}
		view := reducedText(t, reducer, raw.String())

		got := map[string]bool{}
		var rows []int // locations named since the message
		omitted := 0
		for _, line := range strings.Split(view, "\n") {
			if m := numbered.FindStringSubmatch(line); m != nil {
				got[m[1]+"|"+m[2]] = true
				continue
			}
			if m := shared.FindStringSubmatch(line); m != nil {
				// A warning storm names three locations and counts the rest;
				// the shared echo stands for those too.
				if strings.Contains(view, " more)") {
					for _, w := range want {
						if _, text, _ := strings.Cut(w, "|"); text == m[1] {
							got[w] = true
						}
					}
				}
				// A folded cc line names a range, so every raw row in it.
				for _, w := range want {
					n, _ := strconv.Atoi(w[:strings.Index(w, "|")])
					for i := 0; i+1 < len(rows); i += 2 {
						if n >= rows[i] && n <= rows[i+1] {
							got[fmt.Sprintf("%d|%s", n, m[1])] = true
						}
					}
				}
				continue
			}
			if m := marker.FindStringSubmatch(line); m != nil {
				k, _ := strconv.Atoi(m[1])
				omitted += k
				continue
			}
			// Each diagnostic starts its own list of locations.
			if t := strings.TrimSpace(line); strings.HasPrefix(t, "a.c:") || t == level+": odd value" {
				rows = nil
			}
			for _, m := range location.FindAllStringSubmatch(line, -1) {
				first, last, ranged := strings.Cut(m[1]+m[2], "-")
				if !ranged {
					last = first
				}
				a, _ := strconv.Atoi(first)
				b, _ := strconv.Atoi(last)
				rows = append(rows, a, b)
			}
		}
		missing := 0
		for _, w := range want {
			if !got[w] {
				missing++
			}
		}
		if omitted != missing || missing > 0 && level != "warning" {
			t.Fatalf("iteration %d: %d excerpts missing, %d counted\nraw:\n%s\nview:\n%s", iteration, missing, omitted, raw.String(), view)
		}
	}
}
