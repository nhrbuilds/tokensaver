package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

func TestCorrectnessPathConfinement(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0700); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"top.txt": "top content\n", "sub/a.txt": "sub content\n"})
	writeFiles(t, outside, map[string]string{"secret.txt": "SECRET-OUTSIDE\n"})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)

	for _, path := range []string{"top.txt", "./top.txt", filepath.Join(root, "top.txt")} {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": path})
		if err != nil || failed || text != "top content\n" {
			t.Errorf("read %q: %q %v %v", path, text, failed, err)
		}
	}
	for _, path := range []string{"sub/a.txt", filepath.Join(root, "sub", "a.txt")} {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": path, "match": "content"})
		if err != nil || failed || !strings.Contains(text, "sub content") {
			t.Errorf("select %q: %q %v %v", path, text, failed, err)
		}
	}

	nul := string([]byte{0})
	badPaths := []string{
		"../outside/secret.txt",
		filepath.Join("..", "outside", "secret.txt"),
		"sub/../../outside/secret.txt",
		filepath.Join(outside, "secret.txt"),
		"..\\outside\\secret.txt",
		"top" + nul + ".txt",
	}
	for _, path := range badPaths {
		name := strings.ReplaceAll(path, nul, "NUL")
		t.Run(name, func(t *testing.T) {
			text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": path})
			if err != nil {
				t.Fatalf("read protocol error: %v", err)
			}
			if !failed {
				t.Fatalf("read escaped the root: %q", text)
			}
			if strings.Contains(text, "SECRET-OUTSIDE") {
				t.Fatalf("read leaked outside content: %q", text)
			}
			if strings.Contains(path, nul) && !strings.Contains(strings.ToLower(text), "nul") {
				t.Errorf("NUL path refusal does not name the problem: %q", text)
			}
			text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": path, "match": "SECRET"})
			if err != nil {
				t.Fatalf("select protocol error: %v", err)
			}
			if !failed {
				t.Fatalf("select escaped the root: %q", text)
			}
			if strings.Contains(text, "SECRET-OUTSIDE") {
				t.Fatalf("select leaked outside content: %q", text)
			}
		})
	}

	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err == nil {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "link.txt"})
		if err != nil || !failed || strings.Contains(text, "SECRET-OUTSIDE") {
			t.Errorf("symlink escape read: %q %v %v", text, failed, err)
		}
		text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "link.txt", "match": "SECRET"})
		if err != nil || !failed || strings.Contains(text, "SECRET-OUTSIDE") {
			t.Errorf("symlink escape select: %q %v %v", text, failed, err)
		}
	}

	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "missing.txt"})
	if err != nil || !failed {
		t.Fatalf("missing path read: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, "missing.txt") || !strings.Contains(text, "not found") {
		t.Errorf("missing path refusal is unclear: %q", text)
	}
}
