package cli

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPatchNumberedRoundTrip(t *testing.T) {
	tempProject(t)
	files := map[string]string{
		"a.ini":    "one\r\n\r\n  3|three\r\nfour\r\n",
		"b.ini":    "zero\nzero",
		"spec.txt": "Lower the retry limit\n",
	}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	flags := []string{"--numbered", "--context", "spec.txt", "a.ini", "b.ini"}
	got, err := patchCLI(t, "", append([]string{"prompt", "--task", "Make changes"}, flags...)...)
	if err != nil || !strings.Contains(got, "1|one\n2|\n3|  3|three\n4|four\n") || !strings.Contains(got, "1|zero\n2|zero\n") || !strings.Contains(got, "> Lower the retry") || strings.Contains(got, "\r") {
		t.Fatal(got, err)
	}
	base := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(got)
	if len(base) != 2 {
		t.Fatal(got)
	}
	diff := append([]string{"diff"}, flags...)
	if got, err := patchCLI(t, " [ ] ", diff...); err == nil || !strings.Contains(err.Error(), "no changes proposed") || got != "" {
		t.Fatal(got, err)
	}
	send := func(edits string, args ...string) (string, error) {
		return patchCLI(t, fmt.Sprintf(`["%s",%s]`, base[1], edits), args...)
	}
	const edits = `[1,2,3,["   revised"]],[2,2,2,["final"]]`
	got, err = send(edits, diff...)
	if err != nil || !strings.Contains(got, "-\r\n-  3|three\r\n+   revised\r\n") || !strings.Contains(got, "+final\n\\ No newline") || strings.Contains(got, "spec.txt") {
		t.Fatal(got, err)
	}
	for path, want := range files {
		if body, err := os.ReadFile(path); err != nil || string(body) != want {
			t.Fatal("unexpected mutation", path, err)
		}
	}
	for _, bad := range [][]string{
		{"diff", "--numbered", "--context", "spec.txt", "b.ini", "a.ini"},
		{"diff", "--numbered", "a.ini", "b.ini"},
		{"diff", "--context", "spec.txt", "a.ini", "b.ini"},
		{"diff", "--numbered", "--match", "one", "a.ini"},
		{"prompt", "--task", "test", "--numbered", "--focus", "one", "a.ini"},
		{"prompt", "--task", "test", "--numbered", "--match", "one", "a.ini"},
		{"prompt", "--task", "test", "--numbered", "--max-lines", "3", "a.ini"},
		{"prompt", "--task", "test", "--numbered", "--max-chars", "50", "a.ini"},
	} {
		if got, err := send(edits, bad...); err == nil || got != "" {
			t.Fatalf("%v: %q, %v", bad, got, err)
		}
	}
	for _, bad := range []string{`[1,1,1,["password=unit-test-value"]]`, `[3,1,1,["readonly"]]`, `[1,1,1,["x"]],[2,1,3,["y"]]`} {
		if got, err := send(bad, diff...); err == nil || got != "" {
			t.Fatal(bad, got, err)
		}
	}
	if err := os.WriteFile("spec.txt", []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := send(edits, diff...); err == nil || got != "" {
		t.Fatal(got, err)
	}
}
