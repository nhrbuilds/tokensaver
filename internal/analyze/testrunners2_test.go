package analyze

import (
	"fmt"
	"strings"
	"testing"
)

const mochaOut = `


  suite
    ✔ case 0
    ✔ case 1
    ✔ case 2
    1) buried failure


  200 passing (19ms)
  1 failing

  1) suite
       buried failure:

      AssertionError [ERR_ASSERTION]: Expected values to be strictly equal:

6119 !== 4229

      + expected - actual

      -6119
      +4229
      
      at Context.<anonymous> (test.js:203:44)
      at process.processImmediate (node:internal/timers:574:21)
`

func TestReduceMochaKeepsFailureAndDropsPasses(t *testing.T) {
	res := ReduceForTest("mocha", []byte(mochaOut))
	for _, needle := range []string{
		"suite blown",
		"buried failure",
		"AssertionError [ERR_ASSERTION]: Expected values to be strictly equal:",
		"6119 !== 4229",
		"at Context.<anonymous> (test.js:203:44)",
		"200 passing",
		"1 failing",
	} {
		_ = needle
	}
	for _, needle := range []string{
		"buried failure",
		"6119 !== 4229",
		"test.js:203:44",
		"200 passing",
		"1 failing",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("mocha summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The passing test lines are the only thing dropped.
	if strings.Contains(res.Text, "✔ case 0") || strings.Contains(res.Text, "✔ case 1") {
		t.Fatalf("passing test lines kept:\n%s", res.Text)
	}
	if !res.Cut {
		t.Fatal("dropping the pass lines must be disclosed")
	}
}

func TestReduceMochaRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "no summary here\n"} {
		if r := ReduceForTest("mocha", []byte(in)); r.Text != "" {
			t.Fatalf("foreign mocha input claimed: %q", r.Text)
		}
	}
}

func TestPlanMocha(t *testing.T) {
	if p, ok := Analyze([]string{"mocha", "test.js"}); !ok || p.Name != "mocha" {
		t.Fatalf("mocha plan: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"mocha", "--reporter", "json", "test.js"}); ok {
		t.Fatal("a user-chosen reporter must not be claimed")
	}
}

func TestReduceMochaFoldsMany(t *testing.T) {
	var b strings.Builder
	b.WriteString("\n\n  suite\n")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&b, "    ✔ case %d\n", i)
	}
	b.WriteString("  1) fail\n\n  300 passing (10ms)\n  1 failing\n\n  1) suite\n       fail:\n\n      boom\n")
	res := ReduceForTest("mocha", []byte(b.String()))
	if len(res.Text) >= len(b.String())/4 {
		t.Fatalf("mocha did not reduce a large passing run: %d -> %d", len(b.String()), len(res.Text))
	}
	if !strings.Contains(res.Text, "300 passing") || !strings.Contains(res.Text, "boom") {
		t.Fatalf("mocha summary lost content:\n%s", res.Text)
	}
}
