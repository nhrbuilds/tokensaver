package cli

import (
	"os"
	"strings"
	"testing"
)

func TestSelectChangeFlags(t *testing.T) {
	tempProject(t)
	const data = "diff --git a/retry.cfg b/retry.cfg\n--- a/retry.cfg\n+++ b/retry.cfg\n@@ -1 +1 @@\n-wait=1\n+wait=2\n@@ -30 +30 @@\n-x\n+y\n"
	if err := os.WriteFile("review.diff", []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		pass bool
	}{
		{nil, true}, {[]string{"-m", "wait"}, true}, {[]string{"--scope"}, false}, {[]string{"--change", "missing"}, false}, {[]string{"--range", "1-2"}, false}, {[]string{"-m", "wait", "-m", "x"}, false}, {[]string{"--max-lines", "2"}, false}, {[]string{"-m", "absent"}, false},
	} {
		var err error
		out := captureOutput(t, func() {
			err = Run(append(append([]string{"select", "--change", "retry.cfg"}, tc.args...), "review.diff"))
		})
		if (err == nil) != tc.pass || (!tc.pass && out != "") || tc.pass && (!strings.Contains(out, "+wait=2") || strings.Contains(out, "+y") != (len(tc.args) == 0)) {
			t.Fatal(tc, err, out)
		}
	}
}
