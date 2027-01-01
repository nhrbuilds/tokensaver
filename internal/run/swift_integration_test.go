package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// needSwift skips on a machine without the Swift toolchain.
func needSwift(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("swift"); err != nil {
		t.Skipf("no swift toolchain: %v", err)
	}
}

// swiftPackage writes a SwiftPM package whose single source file has n errors
// of the same kind, so a reduction that capped lines would visibly drop most.
func swiftPackage(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "Sources", "App")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "Package.swift"),
		[]byte("// swift-tools-version: 6.0\nimport PackageDescription\nlet package = Package(name: \"App\", targets: [.executableTarget(name: \"App\", path: \"Sources/App\")])\n"), 0600)
	var b strings.Builder
	b.WriteString("import Foundation\n\n")
	for i := 0; i < n; i++ {
		b.WriteString("func f" + itoaTest(i) + "() -> Int {\n")
		b.WriteString("    return \"not an int " + itoaTest(i) + "\"\n}\n\n")
	}
	os.WriteFile(filepath.Join(src, "main.swift"), []byte(b.String()), 0600)
	return dir
}

// The swift analyzer must keep every error the shipped max_lines=40 filter
// drops.
func TestRunSwiftBuildAnalyzer(t *testing.T) {
	needSwift(t)
	dir := swiftPackage(t, 80)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"swift", "build"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "swift" {
		t.Fatalf("swift build should use the swift analyzer, got %q", s.Filter)
	}
	if s.Exit == 0 {
		t.Fatalf("a failing build must fail the run: %+v", s)
	}
	body := out.String()
	// The 80 identical errors fold into one line naming the whole range and
	// the count, so no location is lost.
	if !strings.Contains(body, "error: cannot convert return expression of type 'String' to return type 'Int'") {
		t.Fatalf("no diagnostic kept:\n%s", body)
	}
	if !strings.Contains(body, "(×80)") {
		t.Fatalf("the analyzer did not fold every repetition:\n%s", body)
	}
	if !strings.Contains(body, "main.swift:4-") {
		t.Fatalf("the collapse must name the line range:\n%s", body)
	}
	if s.Returned >= s.Original {
		t.Fatalf("no reduction: %+v", s)
	}
}
