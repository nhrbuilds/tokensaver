package cli

import (
	"regexp"
	"strings"
	"testing"

	"tokensaver/internal/version"
)

// The release-readiness checklist names these CLI entry points. Drive the real
// executable so a flag or command rename cannot drift past the checklist.
func TestReadinessCLICommands(t *testing.T) {
	tempHome(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")

	out, code := runBinary(t, "--help")
	if code != 0 || !strings.Contains(out, "tokensaver") {
		t.Fatalf("--help: exit %d output %.200q", code, out)
	}

	out, code = runBinary(t, "version")
	if code != 0 {
		t.Fatalf("version: exit %d output %.200q", code, out)
	}
	if got, want := out, "tokensaver "+version.Version+"\n"; got != want {
		t.Fatalf("version output %q, want %q", got, want)
	}
	if !regexp.MustCompile(`^tokensaver \d+\.\d+\.\d+$`).MatchString(strings.TrimSpace(out)) {
		t.Fatalf("version is not x.y.z: %q", out)
	}

	checks := []struct {
		argv  []string
		usage string
	}{
		{[]string{"doctor", "--help"}, "Usage: tokensaver doctor"},
		{[]string{"serve", "--help"}, "Usage: tokensaver serve"},
		{[]string{"config", "--help"}, "Usage: tokensaver config"},
		{[]string{"init", "--help"}, "Usage: tokensaver init"},
		{[]string{"analytics", "--help"}, "Usage of tokensaver analytics:"},
		{[]string{"cache", "stats", "--help"}, "Usage: tokensaver cache stats"},
		{[]string{"cache", "clear", "--help"}, "Usage: tokensaver cache clear"},
		{[]string{"brief", "--help"}, "Usage: tokensaver brief"},
		{[]string{"ask", "--help"}, "Usage: tokensaver ask"},
	}
	for _, c := range checks {
		out, code = runBinary(t, c.argv...)
		if code != 0 || !strings.Contains(out, c.usage) {
			t.Errorf("%v: exit %d output %.200q, want %q", c.argv, code, out, c.usage)
		}
	}
}

func TestReadinessCacheCommandsRun(t *testing.T) {
	tempHome(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	for _, name := range []string{"stats", "clear"} {
		out, code := runBinary(t, "cache", name)
		if code != 0 || !strings.Contains(out, "entries=") || !strings.Contains(out, "directory=") {
			t.Errorf("cache %s: exit %d output %.200q", name, code, out)
		}
	}
}
