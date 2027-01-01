package analyze

import (
	"fmt"
	"strings"
	"testing"
)

const ansibleOut = `[WARNING]: No inventory was parsed, only implicit localhost is available
[WARNING]: provided hosts list is empty, only localhost is available.

PLAY [localhost] ***************************************************************

TASK [ok task] *****************************************************************
ok: [localhost] => {
    "msg": "ok"
}

TASK [changed task] ************************************************************
changed: [localhost] => {"changed": true, "dest": "/tmp/out.txt"}

TASK [skipped task] ************************************************************
skipping: [localhost]

TASK [failing with detail] *****************************************************
[ERROR]: Task failed: Module failed: Error executing command: [Errno 2] No such file or directory: b'/nonexistent/binary'
Origin: /tmp/play.yml:15:7

15     - name: failing with detail
         ^ column 7

fatal: [localhost]: FAILED! => {"changed": false, "cmd": ["/nonexistent/binary"], "msg": "Error executing command.", "rc": 2}

PLAY RECAP *********************************************************************
localhost                  : ok=2    changed=1    unreachable=0    failed=1    skipped=1    rescued=0    ignored=0   
`

func TestReduceAnsibleKeepsEveryDiagnostic(t *testing.T) {
	res := ReduceForTest("ansible", []byte(ansibleOut))
	for _, needle := range []string{
		"PLAY [localhost]",
		"TASK [ok task]",
		"TASK [changed task]",
		"TASK [skipped task]",
		"TASK [failing with detail]",
		`changed: [localhost] => {"changed": true, "dest": "/tmp/out.txt"}`,
		"fatal: [localhost]: FAILED!",
		`"rc": 2`,
		"[ERROR]: Task failed: Module failed",
		"Origin: /tmp/play.yml:15:7",
		"PLAY RECAP",
		"localhost                  : ok=2    changed=1    unreachable=0    failed=1    skipped=1    rescued=0    ignored=0",
		"missing",
	} {
		_ = needle
	}
	for _, needle := range []string{
		"PLAY [localhost]",
		"TASK [ok task]",
		"TASK [changed task]",
		"TASK [skipped task]",
		"TASK [failing with detail]",
		`changed: [localhost] => {"changed": true, "dest": "/tmp/out.txt"}`,
		"fatal: [localhost]: FAILED!",
		`"rc": 2`,
		"[ERROR]: Task failed: Module failed",
		"Origin: /tmp/play.yml:15:7",
		"PLAY RECAP",
		"localhost                  : ok=2    changed=1    unreachable=0    failed=1    skipped=1    rescued=0    ignored=0",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("ansible summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The decorative asterisk padding is gone.
	if strings.Contains(res.Text, "***") {
		t.Fatalf("asterisk padding kept:\n%s", res.Text)
	}
	// The ok/skipping markers and the ok body are dropped.
	for _, noise := range []string{"ok: [localhost]", "skipping: [localhost]", `"msg": "ok"`} {
		if strings.Contains(res.Text, noise) {
			t.Fatalf("ansible ok-marker noise kept (%q):\n%s", noise, res.Text)
		}
	}
	if !res.Cut {
		t.Fatal("a cut reduction must be disclosed")
	}
}

func TestReduceAnsibleFoldsALargePlay(t *testing.T) {
	var b strings.Builder
	b.WriteString("PLAY [localhost] " + strings.Repeat("*", 60) + "\n\n")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "TASK [task %d] %s\n", i, strings.Repeat("*", 60))
		fmt.Fprintf(&b, "ok: [localhost] => {\n    \"msg\": \"result %d\"\n}\n\n", i)
	}
	fmt.Fprintf(&b, "TASK [fail] %s\n", strings.Repeat("*", 60))
	b.WriteString("fatal: [localhost]: FAILED! => {\"msg\": \"boom\", \"rc\": 2}\n\n")
	b.WriteString("PLAY RECAP " + strings.Repeat("*", 60) + "\n")
	b.WriteString("localhost : ok=100 failed=1\n")
	raw := b.String()
	res := ReduceForTest("ansible", []byte(raw))
	if len(res.Text) >= len(raw)/4 {
		t.Fatalf("a large play should reduce hard: %d -> %d", len(raw), len(res.Text))
	}
	// All 101 task headers survive.
	if n := strings.Count(res.Text, "TASK ["); n != 101 {
		t.Fatalf("want 101 task headers, got %d", n)
	}
	for _, needle := range []string{"TASK [fail]", `"msg": "boom"`, "PLAY RECAP", "ok=100 failed=1"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("large-play summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceAnsibleRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "PLAY [x]\n"} {
		if r := ReduceForTest("ansible", []byte(in)); r.Text != "" {
			t.Fatalf("foreign ansible input claimed: %q", r.Text)
		}
	}
}

func TestPlanAnsible(t *testing.T) {
	if p, ok := Analyze([]string{"ansible-playbook", "play.yml"}); !ok || p.Name != "ansible" {
		t.Fatalf("ansible plan: %v %q", ok, p.Name)
	}
	if strings.Join(mustPlan(t, []string{"ansible-playbook", "-i", "hosts", "play.yml"}).Argv, " ") != "ansible-playbook -i hosts play.yml" {
		t.Fatal("ansible argv was rewritten")
	}
}

func mustPlan(t *testing.T, argv []string) Plan {
	t.Helper()
	p, ok := Analyze(argv)
	if !ok {
		t.Fatalf("%v was not claimed", argv)
	}
	return p
}
