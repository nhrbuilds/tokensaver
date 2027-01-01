package patch

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func proposal(t *testing.T, files []File, edits ...any) []byte {
	t.Helper()
	b, err := json.Marshal(append([]any{Base(files, nil)}, edits...))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func apply(t *testing.T, files []File, diff string, expected []string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git required for round trip")
	}
	root := t.TempDir()
	for _, f := range files {
		path := filepath.Join(root, f.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f.Text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "apply", "-")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES="+filepath.Dir(root))
	cmd.Stdin = strings.NewReader(diff)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s\n%s", err, output, diff)
	}
	for i, f := range files {
		body, err := os.ReadFile(filepath.Join(root, f.Path))
		if err != nil || string(body) != expected[i] {
			t.Fatalf("%s got %q, expected %q (%v)\n%s", f.Path, body, expected[i], err, diff)
		}
	}
}

func TestMultiFile(t *testing.T) {
	files := []File{{"src/fee.go", "one\ntwo\nthree\n" + strings.Repeat("unchanged\n", 11) + "end"}, {"x.js", "ab\r\n  cd\r\n\r\nΩ\r\n"}}
	edits := []any{
		[]any{1, []string{"end"}, []string{"fin"}},
		[]any{2, []string{"  cd", ""}, []string{"    ef"}},
		[]any{1, []string{"one"}, []string{"first", "added", "again"}},
		[]any{1, []string{"two"}, []string{}},
	}
	diff, err := Diff(files, nil, proposal(t, files, edits...))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(diff, "@@ -") != 3 || strings.Count(diff, "No newline") != 2 {
		t.Fatal(diff)
	}
	apply(t, files, diff, []string{"first\nadded\nagain\nthree\n" + strings.Repeat("unchanged\n", 11) + "fin", "ab\r\n    ef\r\nΩ\r\n"})
}

func TestEndings(t *testing.T) {
	for _, tt := range []struct {
		input     string
		old, next []string
		want      string
	}{
		{"abc", []string{"abc"}, []string{"def", "new"}, "def\nnew"},
		{"a\nlast", []string{"last"}, []string{}, "a\n"},
		{"a\nb\n", []string{"a"}, []string{}, "b\n"},
		{"a\rb\n", nil, nil, ""},
		{"a\r\nb", []string{"b"}, []string{"t", "r"}, "a\r\nt\r\nr"},
		{"a\n\n", []string{""}, []string{" "}, "a\n \n"},
		{"a\nb\n", []string{"b"}, []string{"--- a/x", "+++ b/y", "@@ -1,1 +1,1 @@"}, "a\n--- a/x\n+++ b/y\n@@ -1,1 +1,1 @@\n"},
	} {
		files := []File{{"a.txt", tt.input}}
		diff, err := Diff(files, nil, proposal(t, files, []any{1, tt.old, tt.next}))
		if tt.want == "" {
			if err == nil || diff != "" {
				t.Fatal("expected rejection")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		apply(t, files, diff, []string{tt.want})
	}
}

func TestRejectProposal(t *testing.T) {
	files := []File{{"d/main.py", "a\na\na\nb\nc\n"}}
	for _, edit := range []string{
		`[1,["a","a"],["z"]]`, `[1,["absent"],["z"]]`, `[1,["b"],["b"]]`,
		`[0,["b"],["z"]]`, `[2,["b"],["z"]]`, `[1,[],["z"]]`, `[1,["b"],null]`, `[1,["b"],[null]]`,
		`[1,["b"],["a\nb"]]`, `[1,["b"],["\u0000"]]`, `[1,["b"],["\ud800"]]`,
		`[1,["b"],["c"]],[1,["b","c"],["x"]]`, `[1,["a","a","a","b","c"],[]]`,
		`[1,["b"],["x"],"extra"]`, `{"id":1}`, `[1,["b"],["x"]]] [`, `[1,["b"],["x"]],[3,["c"],["t"]]`,
	} {
		input := fmt.Appendf(nil, `["%s",%s]`, Base(files, nil), edit)
		if got, err := Diff(files, nil, input); got != "" || err == nil {
			t.Errorf("accepted %s", edit)
		}
	}
	reply := proposal(t, files, []any{1, []string{"b"}, []string{"z"}})
	for _, other := range [][]File{{{"d/main.py", "a\na\na\nb\nchanged\n"}}, {{"d/main.rb", files[0].Text}}} {
		if _, err := Diff(other, nil, reply); err == nil {
			t.Fatal("accepted stale target")
		}
		if _, err := Diff(files, other, reply); err == nil {
			t.Fatal("accepted changed context")
		}
	}
}

func TestRejectPathsAndEndings(t *testing.T) {
	for _, file := range []File{{".git/hooks/x", "b"}, {"/a", "b"}, {"a/../b", "b"}, {"a\nx", "b"}, {"a\\b", "b"}, {"a", "a\r\nb\n"}, {"a", "b\n\x1b[33m"}} {
		files := []File{file}
		if diff, err := Diff(files, nil, proposal(t, files, []any{1, []string{"b"}, []string{"q"}})); err == nil || diff != "" {
			t.Fatalf("accepted %q", file.Path)
		}
	}
}

func TestPatchUnicodeReplacement(t *testing.T) {
	files := []File{{"decode.txt", "literal \uFFFD\n"}}
	if ValidText("\xff") {
		t.Fatal("accepted invalid UTF-8")
	}
	for _, tc := range []struct {
		encoded string
		want    string
	}{
		{"literal \uFFFD!", "literal \uFFFD!"},
		{"\\uFFFD", "\uFFFD"},
		{"\\ud83d\\uDC36", "🐶"},
		{"\\\\ud800", "\\ud800"},
		{"\\ud800\\ufffd", ""},
		{"\\uDC00", ""},
		{"\\ud800\\uD800", ""},
		{"\\udfff\\udfff", ""},
		{"\\uFFFD\\ud800", ""},
		{"\\\\\\ud800", ""},
	} {
		raw := fmt.Appendf(nil, "[\"%s\",[1,[\"literal \\ufffd\"],[\"%s\"]]]", Base(files, nil), tc.encoded)
		got, err := Diff(files, nil, raw)
		if tc.want == "" {
			if err == nil || got != "" {
				t.Fatalf("accepted %q", tc.encoded)
			}
		} else if err != nil || !strings.Contains(got, "+"+tc.want+"\n") {
			t.Fatalf("%q got %q %v", tc.encoded, got, err)
		}
	}
}
