package cli

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPatchMatch(t *testing.T) {
	tempProject(t)
	const first = "omitted\r\n  before\r\n\r\n  retry = 4\r\n  retry = 4\r\n\t// café\r\n  after\r\nomitted"
	for path, value := range map[string]string{
		"a.ini":    first,
		"b.ini":    "limit = 8\n1\n2\n3\n4\n5\nlimit = 7",
		"spec.txt": "Only change the second retry and the last limit.",
	} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	flags := []string{"--context", "spec.txt", "--match", "retry", "--match", "limit =", "a.ini", "b.ini"}
	prompt, err := patchCLI(t, "", append([]string{"prompt", "--task", "Implement spec.txt"}, flags...)...)
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range []string{
		"Target 1 \"a.ini\"\n...\nC2|  before\nC3|\nL4|  retry = 4\nL5|  retry = 4\nC6|\t// café\nC7|  after\n...\n",
		"Target 2 \"b.ini\"\nL1|limit = 8\nC2|1\nC3|2\n...\nC5|4\nC6|5\nL7|limit = 7\n",
		"Only change the second retry and the last limit.",
	} {
		if strings.Count(prompt, block) != 1 {
			t.Fatalf("expected %q once in %s", block, prompt)
		}
	}
	if strings.Contains(prompt, "omitted") || strings.Contains(prompt, "\r") {
		t.Fatal(prompt)
	}
	base := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(prompt)
	if len(base) != 2 {
		t.Fatal(prompt)
	}
	reply := fmt.Sprintf(`["%s",[1,5,["  retry = 6"]],[2,7,["limit = 9"]]]`, base[1])
	args := append([]string{"diff"}, flags...)
	diff, err := patchCLI(t, reply, args...)
	if err != nil || !strings.Contains(diff, "-  retry = 4\r\n+  retry = 6\r\n") || !strings.Contains(diff, "+limit = 9\n\\ No newline") {
		t.Fatal(err, diff)
	}
	unchanged, err := os.ReadFile("a.ini")
	if err != nil || string(unchanged) != first {
		t.Fatal("modified file", err)
	}
	for _, invalid := range [][]string{
		{"diff", "--context", "spec.txt", "a.ini", "b.ini"},
		{"diff", "--context", "spec.txt", "--match", "limit =", "--match", "retry", "a.ini", "b.ini"},
		{"diff", "--context", "spec.txt", "--match", "retry", "--match", "limit =", "b.ini", "a.ini"},
	} {
		if out, err := patchCLI(t, reply, invalid...); err == nil || out != "" {
			t.Fatal(invalid, out, err)
		}
	}
	for _, bad := range []string{
		strings.Replace(reply, "1,5", "1,3", 1),
		strings.Replace(reply, "2,7", "2,4", 1),
		strings.Replace(reply, "limit = 9", "password=test-credential-check", 1),
	} {
		if out, err := patchCLI(t, bad, args...); err == nil || out != "" {
			t.Fatal(bad, out, err)
		}
	}
	// An edit to an omitted line also invalidates the proposal.
	if err := os.WriteFile("a.ini", []byte(first+" updated"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := patchCLI(t, reply, args...); err == nil || out != "" {
		t.Fatal(out, err)
	}
}

func TestPatchMatchRefusesIncompletePrompts(t *testing.T) {
	tempProject(t)
	for path, value := range map[string]string{
		"hits":     "retry=4\n\n\n\nretry=6\n",
		"missing":  "other\n",
		"filtered": "retry=4\n\n\npassword=test-credential-check\n",
	} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, extra := range [][]string{
		{"hits", "missing"}, {"filtered"}, {"--match", "absent", "hits"},
		{"--focus", "retry", "hits"}, {"--match", "retry", "hits"},
		{"--max-lines", "7", "hits"}, {"--max-chars", "220", "hits"},
	} {
		args := append([]string{"prompt", "--task", "update", "--match", "retry"}, extra...)
		if got, err := patchCLI(t, "", args...); err == nil || got != "" {
			t.Fatal(extra, got, err)
		}
	}
}

func TestPatchReadOnlyLog(t *testing.T) {
	tempProject(t)
	var log strings.Builder
	for i := range 750 {
		fmt.Fprintf(&log, "INFO worker %d completed\n", i)
		if i == 320 {
			log.WriteString("WARN retry limit reached\nFAIL retry limit expected 5 got 3\n")
		}
	}
	for path, value := range map[string]string{"worker.ini": "retry=3\n", "build.log": log.String(), "build.txt": log.String()} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"prompt", "--task", "Fix the retry limit", "--match", "retry", "--context", "build.log", "worker.ini"}
	prompt, err := patchCLI(t, "", args...)
	if err != nil || !strings.Contains(prompt, "expand repeat") || !strings.Contains(prompt, "> WARN retry limit reached\n> FAIL retry limit expected 5 got 3\n") {
		t.Fatal(prompt, err)
	}
	base := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(prompt)
	if len(base) != 2 {
		t.Fatal(prompt)
	}
	reply := fmt.Sprintf(`["%s",[1,1,["retry=5"]]]`, base[1])
	diff := []string{"diff", "--match", "retry", "--context", "build.log", "worker.ini"}
	if got, err := patchCLI(t, reply, diff...); err != nil || !strings.Contains(got, "+retry=5") {
		t.Fatal(got, err)
	}
	if err := os.WriteFile("build.log", []byte(log.String()+"INFO worker 750 completed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := patchCLI(t, reply, diff...); err == nil || got != "" {
		t.Fatal(got, err)
	}
	args[len(args)-2] = "build.txt"
	if got, err := patchCLI(t, "", args...); err == nil || got != "" {
		t.Fatal("non-log silently grouped", got)
	}
}

func TestPatchTinyModule(t *testing.T) {
	tempProject(t)
	const src = "DEFAULT = 5\n\n\ndef get(options):\n    return options.get('rate') or DEFAULT\n"
	for path, data := range map[string]string{"rate.py": src, "other.py": "DEFAULT = 1\n"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"prompt", "--task", "Allow zero", "--match", "rate", "rate.py"}
	got, err := patchCLI(t, "", args...)
	if err != nil || !strings.Contains(got, "C1|DEFAULT = 5") || !strings.Contains(got, "L5|    return") {
		t.Fatal(got, err)
	}
	if out, err := patchCLI(t, "", append(args, "other.py")...); err == nil || out != "" {
		t.Fatal(out, err)
	}
}
