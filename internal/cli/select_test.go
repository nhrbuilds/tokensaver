package cli

import (
	"os"
	"testing"
)

func TestSelectCLI(t *testing.T) {
	tempProject(t)
	for _, name := range []string{"x.txt", "y.txt"} {
		if err := os.WriteFile(name, []byte("one\ntwo\nthree\nfour\nlast"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	got := captureOutput(t, func() { err = Run([]string{"select", "-r", "3,1-2", "--match", "two", "-m", "last", "x.txt", "y.txt"}) })
	const body = "\nL1-3\none\ntwo\nthree\nL5-5 (no final LF)\nlast\n"
	if err != nil || got != "\"x.txt\""+body+"\"y.txt\""+body {
		t.Fatal(got, err)
	}
	for _, args := range [][]string{{"-r", "3-1"}, {"-r", "1,6"}, {"--scope", "-r", "1"}, {"--scope", "-m", "two", "--context", "1"}, {"-m", "one", "--max-lines", "2"}, {}} {
		got = captureOutput(t, func() { err = Run(append(append([]string{"select"}, args...), "x.txt")) })
		if err == nil || got != "" {
			t.Fatal(args, got, err)
		}
	}
}

func TestExceptCLI(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("app.log", []byte("ready 1\nready 2\nbad 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	got := captureOutput(t, func() { err = Run([]string{"select", "--exclude", "ready [0-9]+", "-m", "ready 2", "app.log"}) })
	if err != nil || got != "\"app.log\"\n1 of 3 lines excluded by \"ready [0-9]+\"\nL2-3\nready 2\nbad 3\n" {
		t.Fatal(err, got)
	}
}

func TestSelectDuplicatesCLI(t *testing.T) {
	tempProject(t)
	for file, raw := range map[string]string{"a": "item\none\ntwo\nitem", "b": "item\none\n"} {
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	got := captureOutput(t, func() { err = Run([]string{"select", "--duplicates", "--context", "1", "a", "b"}) })
	want := "\"a\" repeated nonblank lines + diagnostics, context 1 (4/4 lines shown)\nL1-4 (no final LF)\nitem\none\ntwo\nitem\n\"b\" repeated nonblank lines + diagnostics, context 1 (0/2 lines shown)\n"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, args := range [][]string{{"-m", "one", "a"}, {"-r", "1", "a"}, {"--scope", "a"}, {"--exclude", "one", "a"}, {"--context", "-1", "a"}, {"a", "absent"}, {}} {
		got = captureOutput(t, func() { err = Run(append([]string{"select", "--duplicates"}, args...)) })
		if err == nil || got != "" {
			t.Fatal(args, got, err)
		}
	}
}
