package analyze

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlanTsc(t *testing.T) {
	for _, argv := range [][]string{
		{"tsc"},
		{"tsc", "--noEmit"},
		{"npx", "tsc"},
		{"yarn", "tsc"},
	} {
		p, ok := Analyze(argv)
		if !ok || p.Name != "tsc" {
			t.Fatalf("%v: got ok=%v name=%q", argv, ok, p.Name)
		}
		// No flag is injected: tsc writes its diagnostics as text, which is
		// what recall should hold.
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v: argv was rewritten: %q", argv, p.Argv)
		}
	}
	// --showConfig prints configuration, and --watch/--build loop.
	for _, argv := range [][]string{
		{"tsc", "--showConfig"},
		{"tsc", "--watch"},
		{"tsc", "-w"},
		{"tsc", "--build"},
		{"tsc", "-b"},
	} {
		if _, ok := Analyze(argv); ok {
			t.Fatalf("%v must not be claimed", argv)
		}
	}
	if _, ok := Analyze([]string{"node", "script.js"}); ok {
		t.Fatal("node was claimed by the tsc analyzer")
	}
}

func TestReduceTscFoldsFlood(t *testing.T) {
	// 150 identical errors on consecutive lines, non-TTY form.
	var b strings.Builder
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&b, "big.ts(%d,14): error TS2322: Type 'string' is not assignable to type 'number'.\n", i+1)
	}
	res := ReduceForTest("tsc", []byte(b.String()))
	if !strings.Contains(res.Text, "big.ts(1-150): error TS2322") {
		t.Fatalf("flood not folded to a range:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "(×150)") {
		t.Fatalf("count missing:\n%s", res.Text)
	}
	if strings.Count(res.Text, "\n") != 0 {
		t.Fatalf("flood should be one line:\n%s", res.Text)
	}
}

func TestReduceTscKeepsDistinctAndSummary(t *testing.T) {
	raw := "a.ts(1,7): error TS2322: Type 'string' is not assignable to type 'number'.\n" +
		"a.ts(2,1): error TS2304: Cannot find name 'unknownFn'.\n" +
		"a.ts(3,24): error TS2322: Type 'number' is not assignable to type 'string'.\n"
	res := ReduceForTest("tsc", []byte(raw))
	for _, needle := range []string{
		"a.ts(1,7): error TS2322",
		"a.ts(2,1): error TS2304",
		"a.ts(3,24): error TS2322",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("tsc summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceTscPrettyDropsCodeFrames(t *testing.T) {
	// The TTY form, with colour already stripped and a code frame under each
	// diagnostic. The frame must go; the diagnostics and the summary table
	// must stay.
	raw := "a.ts:1:7 - error TS2322: Type 'string' is not assignable to type 'number'.\n" +
		"\n" +
		"1 const x: number = \"a\";\n" +
		"        ~\n" +
		"\n" +
		"a.ts:2:1 - error TS2304: Cannot find name 'unknownFn'.\n" +
		"\n" +
		"2 unknownFn();\n" +
		"\n" +
		"Found 2 errors in 1 file.\n"
	res := ReduceForTest("tsc", []byte(raw))
	if !strings.Contains(res.Text, "a.ts(1,7): error TS2322") {
		t.Fatalf("pretty diagnostic not read:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a.ts(2,1): error TS2304") {
		t.Fatalf("second pretty diagnostic dropped:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "Found 2 errors in 1 file.") {
		t.Fatalf("summary line dropped:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "1 | const x: number") || strings.Contains(res.Text, "~") {
		t.Fatalf("code frame wrong:\n%s", res.Text)
	}
}

func TestReduceTscStripsANSI(t *testing.T) {
	// Colour codes wrap the file name and line numbers in pretty mode.
	raw := "\x1b[96ma.ts\x1b[0m:\x1b[93m1\x1b[0m:\x1b[93m7\x1b[0m - \x1b[91merror\x1b[0m\x1b[90m TS2322: \x1b[0mType 'string' is not assignable to type 'number'.\n"
	res := ReduceForTest("tsc", []byte(raw))
	if !strings.Contains(res.Text, "a.ts(1,7): error TS2322") {
		t.Fatalf("ANSI not stripped before matching:\n%s", res.Text)
	}
}

func TestReduceTscRejectsNonTsc(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "src/x.go(1,1): error: boom\n"} {
		if r := ReduceForTest("tsc", []byte(in)); r.Text != "" {
			t.Fatalf("non-tsc output claimed: %q", r.Text)
		}
	}
}
