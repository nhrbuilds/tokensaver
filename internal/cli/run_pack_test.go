package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunPackOptIn(t *testing.T) {
	needSh(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	source := strings.Repeat("ready for the next job\n", 200)
	path := filepath.Join(home, "output.log")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, cmd string
		changed   bool
	}{{"", "run", false}, {"pack", "run", true}, {"pack", "bypass", false}, {"templates", "run", true}, {"templates", "bypass", false}, {"off", "run", false}} {
		t.Setenv("TOKENSAVER_RUN", tc.mode)
		got, code := runBinary(t, tc.cmd, "cat", path)
		if code != 0 || (tc.changed && (!strings.Contains(got, "[repeat 200 ×") || !strings.Contains(got, "tokensaver recall "))) || (!tc.changed && got != source) {
			t.Fatal(tc, code, len(got))
		}
	}
}
