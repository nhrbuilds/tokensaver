package analyze

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Requirement 2.2: go test without -v runs exactly as written.
func TestPlanGoTestLeavesNonVerboseRunAlone(t *testing.T) {
	for _, line := range []string{
		"go test ./...",
		"go test -bench . ./...",
		"go test -cover ./...",
		"go test -list . ./...",
	} {
		argv := strings.Fields(line)
		if p, ok := Analyze(argv); ok && !slices.Equal(p.Argv, argv) {
			t.Errorf("%q rewritten to %q", line, strings.Join(p.Argv, " "))
		}
	}
}

// Requirement 2.5: a crash outside pytest's report sections keeps the test
// name and the stack. The output is pytest 9 running a test that aborts.
func TestReducePytestKeepsAbortStack(t *testing.T) {
	raw := `============================= test session starts ==============================
platform linux -- Python 3.14.10, pytest-9.2.0, pluggy-1.7.0 -- /usr/bin/python3
collecting ... collected 2 items

test_crash.py::test_ok PASSED                                            [ 50%]
test_crash.py::test_boom Fatal Python error: Aborted

Current thread 0x00007f706ee98bc0 [python3] (most recent call first):
  File "/work/test_crash.py", line 7 in test_boom
  File "/site-packages/_pytest/python.py", line 187 in pytest_pyfunc_call
  File "/site-packages/pluggy/_callers.py", line 147 in _multicall
  File "<frozen runpy>", line 203 in _run_module_as_main
`
	got := ReduceForTest("pytest", []byte(raw)).Text
	for _, want := range []string{
		"test_crash.py::test_boom",
		`line 7 in test_boom`,
		`line 187 in pytest_pyfunc_call`,
		`line 203 in _run_module_as_main`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// Requirement 2.6: a folded log keeps the whole frame block and the panic
// message line.
func TestFoldLogKeepsCrashBlocks(t *testing.T) {
	traceback := []string{"Traceback (most recent call last):"}
	for i := 1; i <= 20; i++ {
		traceback = append(traceback,
			fmt.Sprintf(`  File "/app/m%d.py", line %d, in step%d`, i, i, i),
			fmt.Sprintf("    step%d()", i+1))
	}
	traceback = append(traceback, "ValueError: bad input")
	for _, c := range []struct {
		name  string
		block []string
	}{
		{"deep Python traceback", traceback},
		{"Rust panic message", []string{
			"thread 'main' panicked at src/main.rs:2:5:",
			"index out of bounds: the len is 3 but the index is 7",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var lines []string
			filler := func(tag string) {
				for i := 0; i < 60; i++ {
					lines = append(lines, fmt.Sprintf("%s request %d served", tag, i))
				}
			}
			filler("before")
			lines = append(lines, c.block...)
			filler("after")
			out, _ := FoldLog(strings.Join(lines, "\n"))
			for _, want := range c.block {
				if !strings.Contains(out, want) {
					t.Errorf("dropped %q", want)
				}
			}
		})
	}
}
