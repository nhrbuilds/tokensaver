package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/analytics"
)

func TestAnalyticsEffectivenessCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	e := analytics.Event{Project: "0123456789abcdef", Tool: "condensed_read", Comparable: true, Original: 4000, Returned: 400}
	if err := analytics.Append(dir, time.Now(), e); err != nil {
		t.Fatal(err)
	}
	out := captureOutput(t, func() {
		if err := analyticsCLI([]string{"--effectiveness", "--global"}); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"TokenSaver Effectiveness", "Last 7 days", "Estimated output tokens", "Output reduction", "Whole-session savings"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q: %s", want, out)
		}
	}
	out = captureOutput(t, func() {
		if err := analyticsCLI([]string{"--effectiveness", "--global", "--json"}); err != nil {
			t.Fatal(err)
		}
	})
	var report analytics.Effectiveness
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json output: %v: %s", err, out)
	}
	if report.Calls != 1 || report.Comparable != 1 || report.Ninety != 1 || report.NinetyPct != 100 {
		t.Fatalf("report: %+v", report)
	}
	if err := analyticsCLI([]string{"--effectiveness", "--by", "tool"}); err == nil {
		t.Fatal("--by must be rejected with --effectiveness")
	}
	_ = filepath.Join
}
