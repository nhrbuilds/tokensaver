package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocateCLI(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "dist"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "a.js"), []byte("--x--x\n--x"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--root", root, "--path", "dist", "--include-deps", "--lang", "js"}
	got := captureOutput(t, func() {
		if err := inspectCLI("locate", append(args, "--counts", "--", "--x")); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.HasSuffix(got, "\"dist/a.js\":2\n") {
		t.Fatal(got)
	}
	for _, bad := range [][]string{nil, {"--columns", "0", "x"}, {"--columns", "1", "--counts", "x"}, {"--columns", "1025", "x"}, {"--columns", "1", "--columns", "2", "x"}} {
		if err := inspectCLI("locate", append(args, bad...)); err == nil {
			t.Fatal(bad)
		}
	}
}
