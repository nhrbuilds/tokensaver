package cli

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPatchReplace(t *testing.T) {
	tempProject(t)
	const src = "a a a_b\n// b b\n"
	for name, text := range map[string]string{"page.js": src, "policy.txt": "use b and c"} {
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	direct, err := patchCLI(t, "", "replace", "--word", "--match", "a", "--with", "b", "--match", "b", "--with", "c", "page.js")
	if err != nil || !strings.Contains(direct, "+b b a_b\n") || !strings.Contains(direct, "+// c c\n") {
		t.Fatal(direct, err)
	}
	flags := []string{"--replace", "--word", "--context", "policy.txt", "--match", "a", "--match", "b", "page.js"}
	prompt, err := patchCLI(t, "", append([]string{"prompt", "--task", "use policy"}, flags...)...)
	if err != nil || !strings.Contains(prompt, "page.js [2 2]") || strings.Contains(prompt, "a_b") || !strings.Contains(prompt, "use b and c") {
		t.Fatal(prompt, err)
	}
	base := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(prompt)
	if len(base) != 2 {
		t.Fatal(prompt)
	}
	reply := fmt.Sprintf(`["%s",["a","b"],["b","c"]]`, base[1])
	diffArgs := append([]string{"diff"}, flags...)
	got, err := patchCLI(t, reply, diffArgs...)
	if err != nil || got != direct {
		t.Fatal(got, err)
	}
	if raw, err := os.ReadFile("page.js"); err != nil || string(raw) != src {
		t.Fatal("changed project")
	}
	for _, name := range []string{"policy.txt", "page.js"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, append(raw, '!'), 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := patchCLI(t, reply, diffArgs...); err == nil || out != "" {
			t.Fatal("accepted stale", name)
		}
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"replace", "--match", "a", "page.js"},
		{"replace", "--match", "a", "--with", "password=test-credential-check", "page.js"}, {"replace", "--match", "a", "--with", "b", "../page.js"},
		{"prompt", "--task", "a", "--replace", "page.js"}, {"prompt", "--task", "a", "--word", "--match", "a", "page.js"},
		append([]string{"prompt", "--task", "a", "--max-lines", "1"}, flags...),
		append([]string{"prompt", "--task", "a", "--structured"}, flags...),
		append([]string{"prompt", "--task", "a", "--context-match", "x"}, flags...),
		diffArgs,
	} {
		if out, err := patchCLI(t, "", args...); err == nil || out != "" {
			t.Fatal(args)
		}
	}
}

func TestPatchReplaceExpectedCounts(t *testing.T) {
	tempProject(t)
	for _, path := range []string{"one", "two"} {
		if err := os.WriteFile(path, []byte("abc abc abcd x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		counts []string
		ok     bool
	}{
		{[]string{"4", "2"}, true}, {[]string{"6", "2"}, false}, {[]string{"4"}, false}, {[]string{"4", "0"}, false}, {[]string{"x", "2"}, false},
	} {
		args := []string{"replace", "--word", "--match", "abc", "--with", "def", "--match", "x", "--with", "y"}
		for _, n := range tc.counts {
			args = append(args, "--expect", n)
		}
		got, err := patchCLI(t, "", append(args, "one", "two")...)
		if tc.ok {
			if err != nil || strings.Count(got, "+def def abcd y") != 2 {
				t.Fatal(got, err)
			}
		} else if err == nil || got != "" {
			t.Fatal("unexpected output", tc.counts, got)
		}
	}
}
