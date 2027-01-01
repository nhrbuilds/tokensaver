package analyze

import (
	"strings"
	"testing"
)

func TestPlanNpmTest(t *testing.T) {
	for _, argv := range [][]string{
		{"npm", "test"},
		{"npm", "test", "--", "--watch=false"},
		{"npm", "run", "test"},
		{"yarn", "test"},
		{"pnpm", "test"},
	} {
		p, ok := Analyze(argv)
		if !ok {
			t.Fatalf("%v was not claimed", argv)
		}
		if p.Name != "npm-test" {
			t.Fatalf("%v claimed by %q", argv, p.Name)
		}
		// The script is run exactly as written: "npm test" may run
		// anything, so injecting a flag could change what it does.
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v was rewritten to %v", argv, p.Argv)
		}
	}
}

// A runner command that is not the test script is left alone.
func TestPlanNpmTestLeavesOtherScripts(t *testing.T) {
	for _, argv := range [][]string{
		{"npm", "install"},
		{"npm", "run", "build"},
		{"npm", "run", "lint"},
		{"yarn", "install"},
		{"pnpm", "add", "left-pad"},
	} {
		if p, ok := Analyze(argv); ok && p.Name == "npm-test" {
			t.Fatalf("%v was claimed by npm-test", argv)
		}
	}
}

// The failure block is the diagnostic: its title, its assertion, its expected
// and received values and its location all survive.
func TestReduceNpmTestKeepsEveryFailure(t *testing.T) {
	raw := "npm notice run npmtest@1.0.0 test\n" +
		"npm notice run jest\n" +
		"FAIL tests/t10.test.js\n" +
		"  ● f10_0\n" +
		"\n" +
		"    expect(received).toBe(expected) // Object.is equality\n" +
		"\n" +
		"    Expected: 1\n" +
		"    Received: 0\n" +
		"\n" +
		"    > 1 | test('f10_0', () => { expect(0).toBe(1); });\n" +
		"        |                                 ^\n" +
		"      2 | test('f10_1', () => { expect(1).toBe(1); });\n" +
		"\n" +
		"      at Object.toBe (tests/t10.test.js:1:33)\n" +
		"\n" +
		"Test Suites: 1 failed, 1 total\n" +
		"Tests:       1 failed, 1 total\n" +
		"Snapshots:   0 total\n" +
		"Time:        0.3 s\n" +
		"Ran all test suites.\n"
	res := ReduceForTest("npm-test", []byte(raw))
	if res.Text == "" {
		t.Fatal("jest output was not recognized")
	}
	for _, want := range []string{
		"FAIL tests/t10.test.js",
		"● f10_0",
		"expect(received).toBe(expected)",
		"Expected: 1",
		"Received: 0",
		"at Object.toBe (tests/t10.test.js:1:33)",
		"Test Suites: 1 failed, 1 total",
		"Tests:       1 failed, 1 total",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("dropped %q:\n%s", want, res.Text)
		}
	}
}

// The source echo stays with its line numbers; the caret line and empty
// context lines say nothing and are dropped.
func TestReduceNpmTestKeepsTheSourceEcho(t *testing.T) {
	raw := "FAIL tests/t10.test.js\n" +
		"  ● f10_0\n" +
		"    > 1 | test('f10_0', () => { expect(0).toBe(1); });\n" +
		"        |                                 ^\n" +
		"      2 | test('f10_1', () => { expect(1).toBe(1); });\n" +
		"      3 |\n" +
		"      at Object.toBe (tests/t10.test.js:1:33)\n" +
		"Test Suites: 1 failed, 1 total\n"
	res := ReduceForTest("npm-test", []byte(raw))
	for _, needle := range []string{"> 1 | test('f10_0'", "2 | test('f10_1'"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("the source echo was lost (%q):\n%s", needle, res.Text)
		}
	}
	if strings.Contains(res.Text, "|                                 ^") || strings.Contains(res.Text, "3 |") {
		t.Fatalf("an empty line survived:\n%s", res.Text)
	}
}

// The package manager's own progress lines are not diagnostics.
func TestReduceNpmTestDropsThePackageManagerNotices(t *testing.T) {
	raw := "npm notice run npmtest@1.0.0 test\n" +
		"npm notice run jest\n" +
		"FAIL a.test.js\n" +
		"  ● x\n" +
		"Test Suites: 1 failed, 1 total\n"
	res := ReduceForTest("npm-test", []byte(raw))
	if strings.Contains(res.Text, "npm notice") {
		t.Fatalf("a package manager notice was kept:\n%s", res.Text)
	}
}

// A stack frame inside a dependency is framework plumbing; a frame that names
// a project file survives.
func TestReduceNpmTestKeepsProjectStackFrames(t *testing.T) {
	raw := "FAIL a.test.js\n" +
		"  ● x\n" +
		"      at Object.toBe (tests/a.test.js:1:33)\n" +
		"      at constructor (/app/node_modules/@babel/parser/src/parse-error.ts:96:45)\n" +
		"Test Suites: 1 failed, 1 total\n"
	res := ReduceForTest("npm-test", []byte(raw))
	if !strings.Contains(res.Text, "at Object.toBe (tests/a.test.js:1:33)") {
		t.Fatalf("the project frame was dropped:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "parse-error.ts") {
		t.Fatalf("a dependency frame was kept:\n%s", res.Text)
	}
}

// A suite that fails to run carries a long prose block. All of it is the
// diagnostic and must survive.
func TestReduceNpmTestKeepsASuiteLevelFailure(t *testing.T) {
	raw := "FAIL ./bad.test.js\n" +
		"  ● Test suite failed to run\n" +
		"\n" +
		"    Jest encountered an unexpected token\n" +
		"\n" +
		"    Details:\n" +
		"\n" +
		"    SyntaxError: /tmp/bad.test.js: Unexpected token (2:12)\n" +
		"\n" +
		"      1 | test('broken', () => {\n" +
		"    > 2 |   const x = ;\n" +
		"        |             ^\n" +
		"      3 | });\n" +
		"\n" +
		"Test Suites: 1 failed, 1 total\n"
	res := ReduceForTest("npm-test", []byte(raw))
	for _, want := range []string{
		"● Test suite failed to run",
		"Jest encountered an unexpected token",
		"SyntaxError: /tmp/bad.test.js: Unexpected token (2:12)",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("dropped %q:\n%s", want, res.Text)
		}
	}
}

// Output from another runner is never claimed: the gate requires jest's own
// summary line.
func TestReduceNpmTestRejectsForeign(t *testing.T) {
	for _, in := range []string{
		"",
		"hello world\n",
		"npm notice run jest\n",
		"Tests: 1 failed\n",
		"FAIL a.test.js\n  ● x\n",
	} {
		if r := ReduceForTest("npm-test", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}
