package cli

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestStructuredPatchRequests(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("price.py", []byte("price = 7\n"), 0600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"--structured", "--create", "test_price.py", "price.py"}
	draft, err := patchCLI(t, "", append([]string{"prompt", "--task", "Change the price", "--task", "Include a test"}, flags...)...)
	if err != nil || !strings.Contains(draft, "1. Change the price\n2. Include a test") {
		t.Fatal(err, draft)
	}
	first, _, _ := strings.Cut(draft, "\n")
	id, ok := strings.CutPrefix(first, "TokenSaver snapshot ")
	id, roles, _ := strings.Cut(id, " ")
	if !ok || len(id) != 20 || roles != "EN" {
		t.Fatal(first)
	}
	reply := fmt.Sprintf(`{"base":"%s","edits":[{"target":1,"old":["price = 7"],"new":["price = 8"]},{"target":2,"old":[],"new":["from price import price","assert price == 8"]}]}`, id)
	args := append([]string{"diff"}, flags...)
	got, err := patchCLI(t, reply, args...)
	if err != nil || !strings.Contains(got, "+price = 8\n") || !strings.Contains(got, "+assert price == 8\n") {
		t.Fatal(got, err)
	}
	if _, err := os.Stat("test_price.py"); !os.IsNotExist(err) {
		t.Fatal("unexpected target write")
	}
	for _, bad := range []string{strings.Replace(reply, "price = 8", "password=test-credential-check", 1), strings.Replace(reply, id, "bad", 1), "[]"} {
		if got, err := patchCLI(t, bad, args...); err == nil || got != "" {
			t.Fatal(err, got)
		}
	}
	if got, err := patchCLI(t, reply, "diff", "--create", "test_price.py", "price.py"); err == nil || got != "" {
		t.Fatal(err, got)
	}
	if err := os.WriteFile("price.py", []byte("price = 7\n# updated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := patchCLI(t, reply, args...); err == nil || got != "" {
		t.Fatal(err, got)
	}
}

func TestPatchTaskLimits(t *testing.T) {
	tempProject(t)
	args := []string{"prompt", "--create", "doc.txt"}
	for i := 1; i <= 8; i++ {
		args = append(args, "--task", fmt.Sprintf("Request %d", i))
	}
	if out, err := patchCLI(t, "", args...); err != nil || !strings.Contains(out, "8. Request 8") {
		t.Fatal(err, out)
	}
	for _, bad := range [][]string{
		append(args, "--task", "nine"), {"prompt", "--create", "doc.txt", "--task", "one", "--task", " "},
		{"prompt", "--create", "doc.txt", "--task", strings.Repeat("a", 5000), "--task", strings.Repeat("b", 4000)},
		{"prompt", "--structured", "--match", "a", "--create", "b.py", "--task", "test", "a.py"},
		{"prompt", "--structured", "--numbered", "--match", "a", "--task", "test", "a.py"},
	} {
		if got, err := patchCLI(t, "", bad...); err == nil || got != "" {
			t.Fatal(err, got)
		}
	}
}

func TestStructuredPatchCoordinates(t *testing.T) {
	tempProject(t)
	const source = "def f():\n    return 4\n"
	if err := os.WriteFile("f.py", []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role, coordinate string
		options          []string
	}{
		{"L", `"line":2,"relative":["return 7"]`, []string{"--match", "return"}},
		{"R", `"first":2,"last":2,"new":["    return 7"]`, []string{"--numbered"}},
	} {
		flags := append([]string{"--structured"}, tc.options...)
		flags = append(flags, "f.py")
		prompt, err := patchCLI(t, "", append([]string{"prompt", "--task", "Change the constant"}, flags...)...)
		header, _, _ := strings.Cut(prompt, "\n")
		parts := strings.Fields(header)
		if err != nil || len(parts) != 4 || parts[3] != tc.role || strings.Contains(prompt, "old must") {
			t.Fatal(prompt, err)
		}
		reply := fmt.Sprintf(`{"base":"%s","edits":[{"target":1,%s}]}`, parts[2], tc.coordinate)
		diff, err := patchCLI(t, reply, append([]string{"diff"}, flags...)...)
		if err != nil || !strings.Contains(diff, "+    return 7\n") {
			t.Fatal(err, diff)
		}
		if got, err := patchCLI(t, reply, append([]string{"diff"}, flags[1:]...)...); err == nil || got != "" {
			t.Fatal(got)
		}
		for _, bad := range []string{strings.Replace(reply, "return 7", "password=test-credential-check", 1), strings.Replace(reply, parts[2], "missing", 1)} {
			if got, err := patchCLI(t, bad, append([]string{"diff"}, flags...)...); err == nil || got != "" {
				t.Fatal(got)
			}
		}
		if b, err := os.ReadFile("f.py"); err != nil || string(b) != source {
			t.Fatal("target changed")
		}
	}
}
