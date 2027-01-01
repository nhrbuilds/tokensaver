package cli

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"tokensaver/internal/run"
)

func TestRecheckCLI(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("requires sh")
	}
	tempProject(t)
	t.Setenv("TOKENSAVER_RUN", "")
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	var err error
	command := func(flags ...string) string {
		args := append([]string{"recheck"}, flags...)
		return captureOutput(t, func() { err = Run(append(args, "--", "sh", "-c", "echo tick >> counter; printf 'data'")) })
	}
	first := command()
	tag, body, _ := strings.Cut(first, "\n")
	if err != nil || run.ValidateCheck(tag) != nil || body != "data" {
		t.Fatal(first, err)
	}
	if got := command("--since", tag); got != "check unchanged\n" || err != nil {
		t.Fatal(got, err)
	}
	first = command("--since", "delta")
	tag, body, _ = strings.Cut(first, " full\n")
	if err != nil || !strings.HasPrefix(tag, "delta:") || body != "data" {
		t.Fatal(first, err)
	}
	if got := command("--since", tag); got != "delta unchanged\n" || err != nil {
		t.Fatal(got, err)
	}
	first = command("--since", "lines")
	tag, body, _ = strings.Cut(first, " full\n")
	if err != nil || !strings.HasPrefix(tag, "lines:") || body != "data" {
		t.Fatal(first, err)
	}
	if got := command("--since", tag); got != "lines unchanged\n" || err != nil {
		t.Fatal(got, err)
	}
	for _, flags := range [][]string{{"--since", ""}, {"--since", "invalid"}, {"--since", "delta", "--cache-ttl", "0"}, {"--since", "lines:bad"}, {"--since", "lines", "--cache-ttl", "0"}} {
		if got := command(flags...); err == nil || got != "" {
			t.Fatal(flags, err, got)
		}
	}
	if calls, e := os.ReadFile("counter"); e != nil || strings.Count(string(calls), "tick") != 6 {
		t.Fatal(e, string(calls))
	}
	out := captureOutput(t, func() { err = Run([]string{"recheck", "--", "sh", "-c", "echo message >&2; exit 19"}) })
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 19 || out != run.NoCheck+"message\n" {
		t.Fatal(out, err)
	}
}
