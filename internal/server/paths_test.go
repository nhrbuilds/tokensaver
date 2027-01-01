package server

import (
	"bytes"
	"fmt"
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

func TestShellPathListing(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("requires slash-separated listings")
	}
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("requires ripgrep")
	}
	t.Setenv("TOKENSAVER_ANALYZE", "")
	root := t.TempDir()
	dir := "worker-output"
	if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 150 {
		if err := os.WriteFile(filepath.Join(root, dir, fmt.Sprintf("task%03d.ts", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--no-config", "--sort", "path", "--files", dir}
	cmd := exec.Command("rg", args...)
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, limits := range []condense.Limits{{Chars: 8000, Lines: 200}, {Chars: 830, Lines: 40}, {Chars: 10, Lines: 1}, {Chars: 8000, Lines: 4}} {
		c := Config{Root: root, Shell: true, Limits: limits, Timeout: 20 * time.Second, Recall: recall.Store{Dir: filepath.Join(t.TempDir(), "recall")}}
		c.InspectTools = true
		if limits.Lines == 200 {
			full, failed := callShellTool(t, c, map[string]any{"command": "rg", "args": args})
			if failed || full != string(data) {
				t.Fatal(full)
			}
		}
		out, failed := callShellTool(t, c, map[string]any{"command": "rg", "args": args, "name": "paths"})
		if failed {
			t.Fatal(out)
		}
		entries, err := c.Recall.List()
		if err != nil || len(entries) != 1 || !strings.HasSuffix(strings.TrimSpace(out), "tokensaver recall "+entries[0].ID) {
			t.Fatal(err, entries, out)
		}
		if _, raw, err := c.Recall.Load(entries[0].ID); err != nil || !bytes.Equal(raw, data) {
			t.Fatal("recall mismatch", err)
		}
		body, _, ok := strings.Cut(out, "\n… ")
		if !ok {
			t.Fatal(out)
		}
		if limits.Lines == 200 {
			if !guard.SamePaths(data, []byte(body)) {
				t.Fatal(body)
			}
			continue
		}
		status, preview, _ := strings.Cut(body, "\n")
		var n int
		if _, err := fmt.Sscanf(status, "exit 0; showing %d of 150 paths", &n); err != nil || n < 0 || n >= 150 {
			t.Fatal(status)
		}
		if limits.Lines == 1 {
			if n != 0 || preview != "" {
				t.Fatal(out)
			}
			continue
		}
		if n == 0 || !fits(out, limits) || !guard.SamePaths(bytes.Join(bytes.SplitAfter(data, []byte{'\n'})[:n], nil), []byte(preview)) {
			t.Fatal(out)
		}
	}
}
