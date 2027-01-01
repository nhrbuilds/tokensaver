package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
)

// writeCFile makes a translation unit with many distinct diagnostics, so a
// reduction that caps lines would visibly drop most of them.
func writeCFile(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("#include <stdio.h>\n\nint main(void) {\n")
	for i := 0; i < 40; i++ {
		b.WriteString("    int v")
		b.WriteString(itoaTest(i))
		b.WriteString(" = \"s\";\n")
	}
	b.WriteString("    return 0;\n}\n")
	path := filepath.Join(dir, "many.c")
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func itoaTest(n int) string {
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

// On macOS gcc is Apple Clang. Request the complete diagnostic set from
// either driver and make conversion errors independent of compiler defaults.
func compilerArgs(t *testing.T, src, dir string) ([]string, bool) {
	t.Helper()
	v, err := exec.Command("gcc", "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	clang := strings.Contains(strings.ToLower(string(v)), "clang")
	args := []string{"gcc", "-c", src, "-o", filepath.Join(dir, "many.o"), "-Werror=int-conversion"}
	if clang {
		args = append(args, "-ferror-limit=0")
	}
	return args, clang
}

// A built-in filter must not block the analyzer: the shipped gcc filter caps
// output and would drop most diagnostics, while the analyzer keeps every one.
func TestBuiltinFilterYieldsToAnalyzer(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("no gcc")
	}
	dir := t.TempDir()
	src := writeCFile(t, dir)
	t.Chdir(dir)
	// testOptions installs a user filter matching only "sh", so the builtin
	// gcc filter is the one in play here.
	o, out, _ := testOptions(t)
	args, clang := compilerArgs(t, src, dir)
	s, err := Command(context.Background(), args, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "cc" {
		t.Fatalf("built-in gcc filter should yield to the cc analyzer, got filter=%q", s.Filter)
	}
	if s.Exit != 1 {
		t.Fatalf("a failing compile should exit 1: %+v", s)
	}
	body := strings.NewReplacer("‘", "'", "’", "'").Replace(out.String())
	if clang {
		if !strings.Contains(body, "incompatible pointer to integer conversion") {
			t.Fatal(body)
		}
		// Depending on Clang's caret layout, the analyzer groups either
		// diagnostics or consecutive source lines. Verify every variable.
		seen := make(map[int]bool)
		for _, m := range regexp.MustCompile(`int v(?:([0-9]+)|⟨([0-9]+)\.\.([0-9]+)⟩) =`).FindAllStringSubmatch(body, -1) {
			lo, _ := strconv.Atoi(m[1])
			hi := lo
			if m[1] == "" {
				lo, _ = strconv.Atoi(m[2])
				hi, _ = strconv.Atoi(m[3])
			}
			for i := lo; i <= hi && i < 40; i++ {
				seen[i] = true
			}
		}
		if len(seen) != 40 {
			t.Fatalf("only %d of 40 diagnostics: %s", len(seen), body)
		}
		return
	}
	// The column changes when the variable grows from v9 to v10.
	// Each error keeps its own source line, so the view is three repeat blocks
	// that expand back to all 40.
	for _, want := range []string{"error: initialization of 'int' from 'char *'", "many.c:⟨4..9⟩:14", "many.c:⟨10..13⟩:14", "many.c:⟨14..43⟩:15", "int v⟨10..39⟩ ="} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s:\n%s", want, body)
		}
	}
}

// A user or project filter is an explicit instruction and must win over the
// analyzer, even when a builtin filter of the same name would yield.
func TestUserFilterBeatsAnalyzer(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("no gcc")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_RUN", "")
	t.Setenv("TOKENSAVER_VERBOSE", "")
	t.Setenv("TOKENSAVER_ANALYZE", "")
	userFile := filepath.Join(home, "filters.toml")
	body := `[filters.gcc]
description = "my gcc filter"
match_command = "^gcc\\b"
keep_lines_matching = ["error:"]
max_lines = 2
`
	if err := os.WriteFile(userFile, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src := writeCFile(t, dir)
	t.Chdir(dir)
	var out, errBuf strings.Builder
	o := Options{
		Stdout:   &out,
		Stderr:   &errBuf,
		Registry: filters.New(filters.Options{UserFile: userFile}),
		Store:    recall.Store{Dir: filepath.Join(home, "recall")},
	}
	args, clang := compilerArgs(t, src, dir)
	s, err := Command(context.Background(), args, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "gcc" {
		t.Fatalf("the user gcc filter should win over the analyzer, got filter=%q", s.Filter)
	}
	// Filter precedence is preserved. A line cap that hides distinct
	// errors must trigger the final diagnostic guard.
	diagnostic := "error: initialization"
	if clang {
		diagnostic = "error: incompatible pointer to integer conversion"
	}
	if !s.Guarded || !strings.Contains(out.String(), "many.c:43:") || strings.Count(out.String(), diagnostic) != 40 {
		t.Fatalf("incomplete filtered diagnostics: %+v\n%s", s, out.String())
	}
}
