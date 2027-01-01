package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

// The MCP shell op must use the ansible analyzer: a large play is reduced to its
// headers, its failures and the recap, and the recap that names the failure is
// never truncated away the way a max_lines filter would.
func TestShellOpUsesAnsibleAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	var b strings.Builder
	b.WriteString("PLAY [localhost] " + strings.Repeat("*", 70) + "\n\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "TASK [task %d] %s\n", i, strings.Repeat("*", 60))
		fmt.Fprintf(&b, "ok: [localhost] => {\n    \"msg\": \"result %d\"\n}\n\n", i)
	}
	b.WriteString("TASK [failing task] " + strings.Repeat("*", 60) + "\n")
	b.WriteString("fatal: [localhost]: FAILED! => {\"msg\": \"Error executing command.\", \"rc\": 2}\n\n")
	b.WriteString("PLAY RECAP " + strings.Repeat("*", 60) + "\n")
	b.WriteString("localhost : ok=80 changed=0 unreachable=0 failed=1\n")
	script := "#!/bin/sh\ncat <<'ANSSIBLE'\n" + b.String() + "ANSSIBLE\nexit 2\n"
	os.WriteFile(filepath.Join(dir, "ansible-playbook"), []byte(script), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "ansible-playbook", "args": []string{"play.yml"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	for _, needle := range []string{"TASK [failing task]", "FAILED!", `"rc": 2`, "PLAY RECAP", "failed=1"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("ansible summary dropped %q:\n%s", needle, got)
		}
	}
	if strings.Contains(got, "***") {
		t.Fatalf("asterisk padding should be stripped:\n%s", got)
	}
	if !strings.Contains(got, "tokensaver recall ") {
		t.Fatalf("a cut summary must offer recall:\n%s", got)
	}
}
