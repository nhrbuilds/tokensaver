package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/condense"
	"tokensaver/internal/guard"
	"tokensaver/internal/recall"
)

func TestShellNumberedSearch(t *testing.T) {
	if _, err := exec.LookPath("grep"); err != nil {
		t.Skip("grep unavailable")
	}
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	path := "worker-output.txt"
	data := strings.Repeat("sample\nINFO job: received\n", 80) + "ERROR job: invalid\n"
	if err := os.WriteFile(filepath.Join(root, path), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{Root: root, Shell: true, Timeout: 30 * time.Second, Limits: condense.Limits{Lines: 200, Chars: 8000}, Recall: recall.Store{Dir: filepath.Join(home, "recall")}}
	args := []string{"-nH", "job", path}
	cmd := exec.Command("grep", args...)
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	out, failed := callShellTool(t, c, map[string]any{"command": "grep", "args": args})
	view, id, ok := strings.Cut(out, "\n… 81 matches: tokensaver recall ")
	if failed || !ok || !guard.SameSearch(raw, []byte(view)) {
		t.Fatal(out)
	}
	if _, body, err := c.Recall.Load(strings.TrimSpace(id)); err != nil || string(body) != string(raw) {
		t.Fatal("recall mismatch", err)
	}
}
