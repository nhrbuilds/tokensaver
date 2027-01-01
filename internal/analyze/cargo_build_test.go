package analyze

import (
	"strings"
	"testing"
)

// Real "cargo build" output for a crate with two mismatched-type errors.
const cargoBuildErrors = `   Compiling cbproj v0.1.0 (/tmp/cbproj)
error[E0308]: mismatched types
 --> src/lib.rs:2:18
  |
2 |     let x: i32 = "s";
  |            ---   ^^^ expected ` + "`i32`" + `, found ` + "`&str`" + `
  |            |
  |            expected due to this

error[E0308]: mismatched types
 --> src/lib.rs:6:21
  |
6 | pub fn b() -> i32 { "nope" }
  |               ---   ^^^^^^ expected ` + "`i32`" + `, found ` + "`&str`" + `
  |               |
  |               expected ` + "`i32`" + ` because of return type

For more information about this error, try ` + "`rustc --explain E0308`" + `.
error: could not compile ` + "`cbproj`" + ` (lib) due to 2 previous errors
`

func TestReduceCargoBuildKeepsError(t *testing.T) {
	res := ReduceForTest("cargo-build", []byte(cargoBuildErrors))
	for _, needle := range []string{
		"error[E0308]: mismatched types",
		"src/lib.rs:2:18",
		"could not compile `cbproj`",
		"rustc --explain E0308",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("cargo build summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// Two identical messages collapse to one line with a count.
	if !strings.Contains(res.Text, "(×2)") {
		t.Fatalf("repeated error not collapsed:\n%s", res.Text)
	}
	// Progress lines are dropped.
	if strings.Contains(res.Text, "Compiling cbproj") {
		t.Fatalf("progress line kept:\n%s", res.Text)
	}
}

func TestReduceCargoBuildWarningStorm(t *testing.T) {
	// 60 identical warnings collapse to one line; the crate summary is kept.
	var b strings.Builder
	b.WriteString("   Compiling cargow v0.1.0\n")
	for i := 0; i < 60; i++ {
		b.WriteString("warning: unused variable: `x`\n")
		b.WriteString(" --> src/lib.rs:")
		b.WriteString(itoa(i + 3))
		b.WriteString(":19\n  |\n")
		b.WriteString("3 | pub fn f() { let x = 1; }\n  |\n\n")
	}
	b.WriteString("warning: `cargow` (lib) generated 60 warnings\n")
	res := ReduceForTest("cargo-build", []byte(b.String()))
	if !strings.Contains(res.Text, "unused variable: `x`") || !strings.Contains(res.Text, "(×60)") {
		t.Fatalf("warning storm not collapsed:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "generated 60 warnings") {
		t.Fatalf("crate summary dropped:\n%s", res.Text)
	}
	if lines := strings.Count(res.Text, "\n"); lines > 3 {
		t.Fatalf("storm should collapse to a few lines, got %d:\n%s", lines+1, res.Text)
	}
}

func TestReduceCargoBuildRejectsNonCargo(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "Compiling x\nFinished dev\n"} {
		if r := ReduceForTest("cargo-build", []byte(in)); r.Text != "" {
			t.Fatalf("non-cargo input claimed: %q", r.Text)
		}
	}
}

// itoa formats a non-negative int without importing strconv in the test.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestPlanCargoBuildHonorsMessageFormat(t *testing.T) {
	// A user-chosen --message-format is theirs; the analyzer stands down.
	if _, ok := Analyze([]string{"cargo", "build", "--message-format=json"}); ok {
		t.Fatal("cargo build with --message-format must not be rewritten")
	}
	if _, ok := Analyze([]string{"cargo", "check"}); !ok {
		t.Fatal("cargo check must be recognized")
	}
	if _, ok := Analyze([]string{"cargo", "clippy"}); !ok {
		t.Fatal("cargo clippy must be recognized")
	}
}
