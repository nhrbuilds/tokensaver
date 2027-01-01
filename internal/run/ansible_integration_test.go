package run

import (
	"context"
	"os"
	"strings"
	"testing"
)

// The ansible analyzer must keep the failing task and the PLAY RECAP that a
// max_lines filter truncates away.
func TestRunAnsibleAnalyzer(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("PLAY [localhost] " + strings.Repeat("*", 70) + "\n\n")
	for i := 0; i < 80; i++ {
		b.WriteString("TASK [task " + itoaTest(i) + "] " + strings.Repeat("*", 60) + "\n")
		b.WriteString("ok: [localhost] => {\n    \"msg\": \"result " + itoaTest(i) + "\"\n}\n\n")
	}
	b.WriteString("TASK [failing task] " + strings.Repeat("*", 60) + "\n")
	b.WriteString("fatal: [localhost]: FAILED! => {\"msg\": \"Error executing command.\", \"rc\": 2}\n\n")
	b.WriteString("PLAY RECAP " + strings.Repeat("*", 60) + "\n")
	b.WriteString("localhost : ok=80 changed=0 unreachable=0 failed=1\n")
	writeShim(t, dir, "ansible-playbook", b.String(), 2)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"ansible-playbook", "play.yml"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "ansible" {
		t.Fatalf("ansible-playbook should use the ansible analyzer, got %q", s.Filter)
	}
	if s.Exit != 2 {
		t.Fatalf("exit %d, want 2", s.Exit)
	}
	body := out.String()
	for _, needle := range []string{"TASK [failing task]", "FAILED!", `"rc": 2`, "PLAY RECAP", "failed=1"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("ansible summary dropped %q:\n%s", needle, body)
		}
	}
	if strings.Contains(body, "***") {
		t.Fatalf("asterisk padding should be stripped:\n%s", body)
	}
	if s.Returned >= s.Original {
		t.Fatalf("no reduction: %+v", s)
	}
}
