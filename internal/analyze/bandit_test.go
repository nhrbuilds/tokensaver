package analyze

import (
	"fmt"
	"strings"
	"testing"
)

const banditOut = `[main]	INFO	profile include tests: None
Run started:2026-12-21 12:59:42.250904+00:00

Test results:
>> Issue: [B404:blacklist] Consider possible security implications associated with the subprocess module.
   Severity: Low   Confidence: High
   CWE: CWE-78 (https://cwe.mitre.org/data/definitions/78.html)
   More Info: https://bandit.readthedocs.io/en/1.9.4/blacklists/blacklist_imports.html#b404-import-subprocess
   Location: ./app.py:2:0
1	import hashlib
2	import subprocess
3	

--------------------------------------------------
>> Issue: [B602:subprocess_popen_with_shell_equals_true] subprocess call with shell=True identified, security issue.
   Severity: High   Confidence: High
   CWE: CWE-78 (https://cwe.mitre.org/data/definitions/78.html)
   More Info: https://bandit.readthedocs.io/en/1.9.4/plugins/b602_subprocess_popen_with_shell_equals_true.html
   Location: ./app.py:6:4
5	def f(user):
6	    subprocess.call("ls " + user, shell=True)
7	    return hashlib.md5(b"x")

--------------------------------------------------
`

func TestReduceBanditKeepsEveryIssue(t *testing.T) {
	res := ReduceForTest("bandit", []byte(banditOut))
	for _, needle := range []string{
		"./app.py:2:0: Low B404: Consider possible security implications associated with the subprocess module.",
		"./app.py:6:4: High B602: subprocess call with shell=True identified, security issue.",
		"CWE-78",
		"confidence High",
		"Run started:",
		"Test results:",
		"2 | import subprocess",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("bandit summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The More Info link is dropped; the source snippet stays.
	for _, noise := range []string{"More Info:", "\timport"} {
		if strings.Contains(res.Text, noise) {
			t.Fatalf("bandit noise kept (%q):\n%s", noise, res.Text)
		}
	}
}

func TestReduceBanditFoldsMany(t *testing.T) {
	var b strings.Builder
	b.WriteString("Run started:x\n\nTest results:\n")
	for i := 0; i < 80; i++ {
		b.WriteString(">> Issue: [B602:subprocess_popen] shell=True identified.\n")
		b.WriteString("   Severity: High   Confidence: High\n")
		b.WriteString("   CWE: CWE-78 (https://x)\n")
		b.WriteString("   More Info: https://y\n")
		fmt.Fprintf(&b, "   Location: ./big.py:%d:4\n", i*3+3)
		fmt.Fprintf(&b, "%d\tcode line\n%d\tsnippet line\n", i*3+3, i*3+4)
		b.WriteString("--------------------------------------------------\n")
	}
	res := ReduceForTest("bandit", []byte(b.String()))
	if !strings.Contains(res.Text, "./big.py:3:4: High B602: shell=True identified.") {
		t.Fatalf("bandit first issue wrong:\n%s", res.Text)
	}
	if n := strings.Count(res.Text, "High B602"); n != 80 {
		t.Fatalf("want 80 issues kept, got %d", n)
	}
}

func TestReduceBanditRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "Test results:\n"} {
		if r := ReduceForTest("bandit", []byte(in)); r.Text != "" {
			t.Fatalf("foreign bandit input claimed: %q", r.Text)
		}
	}
}

func TestPlanBandit(t *testing.T) {
	if p, ok := Analyze([]string{"bandit", "-r", "."}); !ok || p.Name != "bandit" {
		t.Fatalf("bandit plan: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"bandit", "-f", "json", "."}); ok {
		t.Fatal("a user-chosen format must not be claimed")
	}
}
