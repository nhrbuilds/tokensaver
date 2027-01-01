package cli

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestReadOnlyContextMatches(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	source := "package app\nfunc cost(n int) int { return n }\n"
	tests := "package app\nfunc TestCost() {\n x:=cost(-3)\n if x!=0 {panic(\"wrong cost\")}\n}\nfunc TestZero(){_=cost(0)}\n" + strings.Repeat("// other tests\n", 600)
	for path, text := range map[string]string{"main.go": source, "checks_test.go": tests, "notes.txt": "all amounts are in cents\n", "other.go": "package app\n"} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--context", "checks_test.go", "--context", "notes.txt", "--match", "return", "main.go"}
	start := []string{"prompt", "--task", "Fix cost"}
	if out, err := patchCLI(t, "", append(start, args...)...); err == nil || out != "" {
		t.Fatal("full read unexpectedly within budget", out)
	}
	prompt := func(extra ...string) (string, error) {
		prefix := append([]string{}, start...)
		prefix = append(prefix, "--context-match", "cost(")
		prefix = append(prefix, extra...)
		return patchCLI(t, "", append(prefix, args...)...)
	}
	got, err := prompt()
	if err != nil || strings.Contains(got, "other tests") || !strings.Contains(got, "L2-6") || !strings.Contains(got, "wrong cost") || !strings.Contains(got, "all amounts are in cents") || strings.Count(got, "func TestCost") != 1 {
		t.Fatal(got, err)
	}
	base := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(got)
	if len(base) != 2 {
		t.Fatal(got)
	}
	reply := fmt.Sprintf(`["%s",[1,2,["func cost(n int) int { return max(n,0) }"]]]`, base[1])
	diff := append([]string{"diff"}, args...)
	if out, err := patchCLI(t, reply, diff...); err != nil || !strings.Contains(out, "max(n,0)") || strings.Contains(out, "checks_test.go") {
		t.Fatal(out, err)
	}
	for _, extra := range [][]string{{"--context-match", "missing"}, {"--context", "other.go"}, {"--max-lines", "5"}} {
		if out, err := prompt(extra...); err == nil || out != "" {
			t.Fatal(extra, out, err)
		}
	}
	if err := os.WriteFile("checks_test.go", []byte(tests+"// changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := patchCLI(t, reply, diff...); err == nil || out != "" {
		t.Fatal(out, err)
	}
	if err := os.WriteFile("checks_test.go", []byte(tests+"// password=test-credential-check\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := prompt(); err == nil || out != "" {
		t.Fatal(out, err)
	}
}

func TestRefsSourceFlag(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	if err := os.WriteFile("main.go", []byte("package app\nfunc validate(x int) int {\n if x<0 {panic(\"invalid amount\")}\n return x\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	out := captureOutput(t, func() { err = Run([]string{"refs", "--source", "--lang", "go", "invalid amount"}) })
	if err != nil || !strings.Contains(out, "func validate") || !strings.Contains(out, "return x") {
		t.Fatal(out, err)
	}
}
