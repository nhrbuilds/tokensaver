package cli

import (
	"os"
	"strings"
	"testing"
)

func TestDeltaReadAndFilter(t *testing.T) {
	tempProject(t)
	data := strings.Repeat("repeated\r\n", 10) + "last"
	run := func(text string, args ...string) (string, error) {
		var err error
		got := captureOutput(t, func() {
			if args[0] == "filter" {
				setStdin(t, text, func() { err = Run(args) })
				return
			}
			err = Run(args)
		})
		return got, err
	}
	if err := os.WriteFile("example.txt", []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := run("", "read", "--since", "delta", "example.txt")
	tag, body, ok := strings.Cut(out, " full\n")
	if err != nil || !ok || body != data {
		t.Fatal(err, out)
	}
	if got, err := run(data, "filter", "--since", tag); err != nil || got != out {
		t.Fatal(err, got)
	}
	if got, err := run(data+"!", "filter", "--since", tag); err != nil || !strings.HasSuffix(got, `[[11,1,"last!"]]`) {
		t.Fatal(err, got)
	}
	if got, err := run("", "read", "--since", tag, "example.txt"); err != nil || got != "delta unchanged\n" {
		t.Fatal(err, got)
	}
	for _, bad := range [][]string{
		{"filter", "--since", "view"}, {"filter", "--since", "delta", "--strip-noise"},
		{"read", "--since", "delta", "--cache-ttl", "0s", "example.txt"},
		{"read", "--since", "delta", "--adaptive", "example.txt"},
	} {
		if _, err := run("", bad...); err == nil {
			t.Fatal(bad)
		}
	}
}
