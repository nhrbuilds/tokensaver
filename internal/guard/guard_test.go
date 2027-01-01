package guard

import (
	"strings"
	"testing"
)

func TestHides(t *testing.T) {
	for _, c := range []struct {
		name, raw, text string
		want            bool
	}{
		{"crash summarized as zero counts", "INTERNALERROR> Traceback (most recent call last):\nboom\n", "pytest: 0 passed, 0 failed", true},
		{"summary keeps the failure", "FAIL TestX\n--- FAIL: TestX\n", "Go test: 1 failed\n  [FAIL] TestX", false},
		{"clean log has nothing to hide", "all good\nstill good\n", "ok", false},
		{"no errors is not a diagnostic in the text", "error: cannot find module\n", "no errors found", true},
		{"passing test named Error is not a diagnostic", "--- PASS: TestErrorHandling (0.00s)\nok pkg\n", "ok", false},
		{"errors: 0 is success", "build errors: 0\n", "done", false},
		{"fatal kept", "fatal: not a git repository\n", "fatal: not a git repository", false},
		{"error after progress", "test passed PASSED but then fatal: teardown failed", "passed", true},
		{"pytest failure heading", "=== ERROR: setup failed ===", "done", true},
		{"panic dropped", "panic: runtime error: index out of range\n", "3 passed", true},
		{"empty raw", "", "x", false},
	} {
		if got := Hides([]byte(c.raw), []byte(c.text)); got != c.want {
			t.Errorf("%s: Hides = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDangerVocab(t *testing.T) {
	for _, s := range []string{
		"State: Waiting  Reason: CrashLoopBackOff",
		"Back-off restarting failed container: OOMKilled",
		"npm ERR! code ELIFECYCLE",
		"ValueError: nope",
		"INTERNALERROR> boom",
	} {
		if !HasDiagnostic([]byte(s)) {
			t.Errorf("not diagnostic: %q", s)
		}
	}
}

// The guard runs on every failing command, so it has to stay cheap on the
// outputs that matter most: large logs that contain no diagnostic at all.
func BenchmarkHasDiagnosticCleanLog(b *testing.B) {
	log := []byte(strings.Repeat("compiling package number 12345 completed in 0.2s\n", 2000))
	b.SetBytes(int64(len(log)))
	for i := 0; i < b.N; i++ {
		HasDiagnostic(log)
	}
}

func TestDistinctDiagnostics(t *testing.T) {
	if !Hides([]byte("error: A\nerror: B\n"), []byte("error: A\n")) {
		t.Fatal("second failure lost")
	}
}

func TestVerifyFoldedLocations(t *testing.T) {
	raw := []byte("x.c:1:2: error: missing\nx.c:5:2: error: missing\nx.c:9:2: error: missing\n")
	good := "x.c:1-9: error: missing  (×3) [col 2] [step 4]"
	if Hides(raw, []byte(good)) {
		t.Fatal("rejected exact locations")
	}
	for _, bad := range []string{strings.Replace(good, "col 2", "col 3", 1), strings.Replace(good, "step 4", "step 3", 1), strings.Replace(good, "×3", "×2", 1)} {
		if !Hides(raw, []byte(bad)) {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestStylishSections(t *testing.T) {
	raw := "/a.js\n  2:1    error    bad  value here    some-rule\n  5:1  error  bad  value here    some-rule\n/b.js\n  8:3 warning    check  rule\n✖ 3 problems (2 errors, 1 warning)\n"
	got := "/a.js\n  2:1,5:1  error  bad  value here  some-rule\n/b.js\n  8:3  warning  check  rule\n✖ 3 problems (2 errors, 1 warning)"
	if Hides([]byte(raw), []byte(got)) {
		t.Fatal("valid grouped diagnostic rejected")
	}
	for _, s := range []string{strings.Replace(got, "2:1,", "", 1), strings.Replace(got, "/b.js", "/a.js", 1), strings.Replace(got, "bad  value", "bad value", 1), strings.Replace(got, "warning", "error", 1)} {
		if !Hides([]byte(raw), []byte(s)) {
			t.Fatal(s)
		}
	}
}
