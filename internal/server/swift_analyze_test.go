package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

// The MCP shell op must use the swift analyzer: a build with many errors is
// folded to one line naming the whole range and the count, so the 40-line cap
// of the shipped filter's truncation cannot happen.
func TestShellOpUsesSwiftAnalyzer(t *testing.T) {
	if _, err := exec.LookPath("swift"); err != nil {
		t.Skipf("no swift toolchain: %v", err)
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	src := filepath.Join(dir, "Sources", "App")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "Package.swift"),
		[]byte("// swift-tools-version: 6.0\nimport PackageDescription\nlet package = Package(name: \"App\", targets: [.executableTarget(name: \"App\", path: \"Sources/App\")])\n"), 0600)
	var b strings.Builder
	b.WriteString("import Foundation\n\n")
	for i := 0; i < 80; i++ {
		b.WriteString("func f")
		b.WriteString(itoaLocal2(i))
		b.WriteString("() -> Int {\n    return \"not an int\"\n}\n\n")
	}
	os.WriteFile(filepath.Join(src, "main.swift"), []byte(b.String()), 0600)
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 600 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "swift", "args": []string{"build"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	for _, needle := range []string{
		"error: cannot convert return expression of type 'String' to return type 'Int'",
		"(×80)",
		"main.swift:4-",
		"tokensaver recall ",
	} {
		if !strings.Contains(got, needle) {
			t.Fatalf("swift summary dropped %q:\n%s", needle, got)
		}
	}
}

func itoaLocal2(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
