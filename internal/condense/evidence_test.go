package condense

import (
	"strings"
	"testing"
)

func TestDiagnosticContext(t *testing.T) {
	w := Heuristic(Limits{Chars: 500, Lines: 10})
	w.Focus = &Focus{Log: true, Context: 1}
	for _, s := range []string{"skip\nbefore\ner", "ror: broken\nbetween\nfailed\nafter\nskip"} {
		w.Write([]byte(s))
	}
	got, err := w.FinishChecked()
	want := "[diagnostic excerpts: 5 of 7 lines]\n2 before\n3 error: broken\n4 between\n5 failed\n6 after"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
}

func TestStackTraces(t *testing.T) {
	for _, stack := range []string{
		"panic: bad value\n\ngoroutine 1 [running]:\nmain.foo()\n\t/work/main.go:42 +0x10\nmain.main()\n\t/work/main.go:21 +0x10",
		"Traceback (most recent call last):\n  File \"demo.py\", line 3, in <module>\n    foo()\nValueError: bad value",
		"java.lang.RuntimeException: bad value\n  at x.Y.run(Y.java:10)\nCaused by: invalid input",
	} {
		w := Heuristic(Limits{Chars: 2000, Lines: 15})
		w.Focus = &Focus{Adaptive: true, Log: true, Context: 2}
		w.Write([]byte(strings.Repeat("skip\n", 100) + stack))
		got, err := w.FinishChecked()
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(stack, "\n") {
			if !strings.Contains(got, line) {
				t.Fatal(got)
			}
		}
	}
}

func TestAdaptiveSelection(t *testing.T) {
	for _, tc := range []struct {
		data string
		log  bool
		want string
	}{
		{"a\nb\n", false, "a\nb"},
		{"=== RUN   Test01\n=== RUN   Test02\n", true, "=== RUN   Test01\n=== RUN   Test02"},
		{"=== RUN   Test01\n=== RUN   Test02\n=== RUN   Test03\n", true, "=== RUN   Test[01..03]"},
		{"a\nerror: x\nb", true, "[diagnostic excerpts: 1 of 3 lines]\n2 error: x"},
		{"a\nerror: x\nb", false, ""},
		{"a\nb\nc", true, ""},
		{"a\nerror\npanic", true, ""},
		{"x\x00", true, ""},
		{"x\xff", false, ""},
		{strings.Repeat("x", 1600), true, ""},
	} {
		w := Heuristic(Limits{Chars: 150, Lines: 2})
		w.Focus = &Focus{Adaptive: true, Log: tc.log}
		w.Compact = tc.log
		w.Write([]byte(tc.data))
		got, err := w.FinishChecked()
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("got %q, %v want %q", got, err, tc.want)
		}
	}
}

func TestToolchainFrames(t *testing.T) {
	for _, line := range []string{
		"Store.cs(5,29): CS0103: unknown quantity",
		"at Shop.Total() in Store.cs:line 5",
		"Counter.razor(4,1): RZ1000: invalid component",
		"#0 /web/App.php(41): App->run()",
		"bin/app.rb:23:in 'call': NoMethodError",
		"thread 'worker' panicked at src/lib.rs:4:10",
		"ld: undefined reference to helper",
		"#1 Login.build (package:app/login.dart:33:2)",
		"src/App.tsx(4,9): TS2322: not assignable",
		"at render (pages/index.vue:3:7)",
		"e: file:///app/Store.kt:4:7 Unresolved reference",
		"stack traceback:",
		"build.sh: line 19: unbound variable",
		"App.swift:42: Fatal error",
		"E   AssertionError: mismatch",
	} {
		w := Heuristic(Limits{Chars: 1024, Lines: 3})
		w.Focus = &Focus{Log: true}
		w.Write([]byte("before\n" + line + "\nafter"))
		got, err := w.FinishChecked()
		if err != nil || !strings.Contains(got, "2 "+line) {
			t.Errorf("%s: %v %q", line, err, got)
		}
	}
	w := Heuristic(Limits{Chars: 1024, Lines: 3})
	w.Focus = &Focus{Log: true}
	w.Write([]byte("Build succeeded.\n    0 Warning(s)\n    0 Error(s)"))
	if got, err := w.FinishChecked(); err == nil {
		t.Fatalf("success summary treated as failure: %s", got)
	}
}
