package cli

import (
	"os"
	"strings"
	"testing"
)

func TestPackCLI(t *testing.T) {
	tempProject(t)
	run := func(input string, args ...string) (string, error) {
		t.Helper()
		file, err := os.CreateTemp(t.TempDir(), "input")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err = file.WriteString(input); err != nil {
			t.Fatal(err)
		}
		if _, err = file.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		old := os.Stdin
		os.Stdin = file
		defer func() { os.Stdin = old }()
		out := captureOutput(t, func() { err = Run(append([]string{"pack"}, args...)) })
		return out, err
	}
	s := strings.Repeat("item loaded\r\n", 300) + "END"
	view, err := run(s)
	if err != nil || len(view) >= len(s)/4 || !strings.Contains(view, "[repeat ") {
		t.Fatal(view, err)
	}
	if data, err := run(view, "--expand"); data != s || err != nil {
		t.Fatal(data, err)
	}
	for _, s := range []string{"\x00", "\xff", view + "!"} {
		if result, err := run(s, "--expand"); err == nil || result != "" {
			t.Fatal(result, err)
		}
	}
	if _, err := run(s, "bad"); err == nil {
		t.Fatal("ignored filename")
	}
}
