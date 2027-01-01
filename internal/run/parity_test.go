package run

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/recall"
)

// Requirement 2.1: the child exits with output still pending and the consumer
// pauses well past the 500 ms grace. Every byte must still arrive.
func TestSlowConsumerGetsEveryByte(t *testing.T) {
	needShell(t)
	for _, c := range []struct {
		name string
		size int
		pass bool
		// first is the size of the child's first burst.
		first int
	}{
		{"bypass 100000", 100000, true, 8192},
		{"bypass 150000", 150000, true, 0},
		{"over the recall limit", recall.MaxBytes + 100000, false, recall.MaxBytes},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, _, _ := testOptions(t)
			o.Pass = c.pass
			pr, pw, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer pr.Close()
			o.Stdout = pw
			// The loss depends on how the reads fall. A small first burst, a
			// pause, then one large write leaves tokensaver blocked on a full
			// chunk while the child can still finish writing and exit.
			dir := t.TempDir()
			head, rest := filepath.Join(dir, "head"), filepath.Join(dir, "rest")
			for path, n := range map[string]int{head: c.first, rest: c.size - c.first} {
				if err := os.WriteFile(path, make([]byte, n), 0600); err != nil {
					t.Fatal(err)
				}
			}
			argv := []string{shell, "-c", `cat "$0"; sleep 0.2; cat "$1"`, head, rest}
			done := make(chan Summary, 1)
			go func() {
				defer pw.Close()
				s, err := Command(context.Background(), argv, o)
				if err != nil {
					t.Error(err)
				}
				done <- s
			}()
			time.Sleep(2 * time.Second)
			got, err := io.Copy(io.Discard, pr)
			if err != nil {
				t.Fatal(err)
			}
			s := <-done
			if got != int64(c.size) {
				t.Fatalf("delivered %d of %d bytes (exit %d)", got, c.size, s.Exit)
			}
		})
	}
}

// fakeTool puts a script on PATH that prints machine when it is given the
// injected flag and plain otherwise, and exits 1 like a linter with findings.
func fakeTool(t *testing.T, name, flag, machine, plain string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = '" + flag + "' ]; then\ncat <<'JSON'\n" +
		machine + "\nJSON\n    exit 1\n  fi\ndone\ncat <<'TXT'\n" + plain + "\nTXT\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Requirement 2.3: when the reducer understood the injected format, that
// format never reaches stdout.
func TestInjectedMachineFormatIsNeverPrinted(t *testing.T) {
	needShell(t)
	ruffIssue := func(row int) string {
		r := strconv.Itoa(row)
		return `  {
    "cell": null,
    "code": "F401",
    "end_location": {"column": 10, "row": ` + r + `},
    "filename": "/work/app/a.py",
    "fix": null,
    "location": {"column": 8, "row": ` + r + `},
    "message": "` + "`os`" + ` imported but unused",
    "noqa_row": ` + r + `,
    "severity": "error",
    "url": "https://docs.astral.sh/ruff/rules/unused-import"
  }`
	}
	for _, c := range []struct {
		name, tool, flag, machine, plain, finding string
		argv                                      []string
	}{
		{
			// The reduction lacks the word "error" that the JSON holds.
			name: "guard fallback", tool: "ruff", flag: "--output-format=json",
			machine: "[\n" + ruffIssue(1) + ",\n" + ruffIssue(2) + "\n]",
			plain:   "a.py:1:8: F401 `os` imported but unused",
			finding: "F401", argv: []string{"ruff", "check"},
		},
		{
			// A report under rawThreshold skips the reducer altogether.
			name: "small report", tool: "shellcheck", flag: "--format=json",
			machine: `[{"file":"a.sh","line":2,"endLine":2,"column":6,"endColumn":8,"level":"info","code":2086,"message":"Double quote to prevent globbing."}]`,
			plain:   "In a.sh line 2: SC2086",
			finding: "2086", argv: []string{"shellcheck", "a.sh"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeTool(t, c.tool, c.flag, c.machine, c.plain)
			o, out, _ := testOptions(t)
			s, err := Command(context.Background(), c.argv, o)
			if err != nil {
				t.Fatal(err)
			}
			if s.Exit != 1 {
				t.Fatalf("exit %d, want 1", s.Exit)
			}
			if !strings.Contains(out.String(), c.finding) {
				t.Fatalf("finding %s missing:\n%s", c.finding, out.String())
			}
			if strings.Contains(out.String(), `"code":`) {
				t.Fatalf("machine format printed (guarded=%t filter=%q):\n%s", s.Guarded, s.Filter, out.String())
			}
		})
	}
}
