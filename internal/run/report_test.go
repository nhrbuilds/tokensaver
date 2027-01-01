package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/recall"
)

// vitestShim puts a vitest first on PATH that writes a report and prints
// only one short line.
func vitestShim(t *testing.T) {
	t.Helper()
	needShell(t)
	dir := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --outputFile=*) out=\"${a#--outputFile=}\";; esac; done\n" +
		"echo 'console warning'\ncat >\"$out\" <<'J'\n" +
		`{"numPassedTests":1,"numFailedTests":1,"numTotalTests":2,"testResults":[{"name":"/w/calc.test.js","status":"failed","assertionResults":[{"status":"failed","fullName":"total","failureMessages":["expected 450 to be 400"]}]}]}` +
		"\nJ\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "vitest"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TOKENSAVER_ANALYZE", "")
}

func TestRunReportSummaryWithTinyConsole(t *testing.T) {
	vitestShim(t)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"vitest", "run"}, o)
	if err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if s.Comparable {
		t.Fatal("injected vitest report counted as human-readable baseline")
	}
	if s.Exit != 1 || !strings.Contains(got, "expected 450 to be 400") {
		t.Fatalf("exit %d, summary dropped:\n%s", s.Exit, got)
	}
	_, raw, err := o.Store.Load(s.ID)
	if err != nil {
		t.Fatalf("no recall entry: %v\n%s", err, got)
	}
	for _, want := range []string{`"numFailedTests":1`, "console warning"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("recall entry lacks %q:\n%s", want, raw)
		}
	}
}

func TestRunReportSummaryWithoutRecall(t *testing.T) {
	vitestShim(t)
	o, out, _ := testOptions(t)
	o.Store = recall.Store{}
	if _, err := Command(context.Background(), []string{"vitest", "run"}, o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"expected 450 to be 400", "console warning", "tokensaver: exit 1"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q:\n%s", want, out.String())
		}
	}
}
