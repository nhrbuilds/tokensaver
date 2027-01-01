package analyze

import (
	"fmt"
	"strings"
	"testing"
)

func TestReducePrettierGroupsByDirectory(t *testing.T) {
	var b strings.Builder
	b.WriteString("Checking formatting...\n")
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&b, "[warn] src/components/Button%d.tsx\n", i)
	}
	fmt.Fprintf(&b, "[warn] src/pages/Home%d.tsx\n", 0)
	b.WriteString("[warn] Code style issues found in 4 files. Run Prettier with --write to fix.\n")
	res := ReduceForTest("prettier", []byte(b.String()))
	if !strings.Contains(res.Text, "src/components/ Button0.tsx Button1.tsx Button2.tsx") {
		t.Fatalf("components group wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "src/pages/ Home0.tsx") {
		t.Fatalf("pages group wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "Code style issues found in 4 files") {
		t.Fatalf("summary dropped:\n%s", res.Text)
	}
	for i := 0; i < 3; i++ {
		if !strings.Contains(res.Text, fmt.Sprintf("Button%d.tsx", i)) {
			t.Fatalf("file dropped: Button%d.tsx", i)
		}
	}
}

func TestReducePrettierListDifferent(t *testing.T) {
	raw := "src/a/One.ts\nsrc/a/Two.ts\nsrc/b/Three.ts\n"
	res := ReduceForTest("prettier", []byte(raw))
	if !strings.Contains(res.Text, "src/a/ One.ts Two.ts") {
		t.Fatalf("dir a wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "src/b/ Three.ts") {
		t.Fatalf("dir b wrong:\n%s", res.Text)
	}
}

func TestReducePrettierRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "const x = 1;\n"} {
		if r := ReduceForTest("prettier", []byte(in)); r.Text != "" {
			t.Fatalf("foreign prettier input claimed: %q", r.Text)
		}
	}
}

func TestPlanPrettier(t *testing.T) {
	if p, ok := Analyze([]string{"prettier", "--check", "src"}); !ok || p.Name != "prettier" {
		t.Fatalf("prettier --check plan: %v %q", ok, p.Name)
	}
	if p, ok := Analyze([]string{"prettier", "--list-different", "src"}); !ok || p.Name != "prettier" {
		t.Fatalf("prettier --list-different plan: %v %q", ok, p.Name)
	}
	// A plain formatting run writes to stdout and must be left alone.
	if _, ok := Analyze([]string{"prettier", "src/a.ts"}); ok {
		t.Fatal("a bare prettier run must not be claimed")
	}
	if _, ok := Analyze([]string{"prettier", "--write", "src"}); ok {
		t.Fatal("prettier --write must not be claimed")
	}
}

// ── black / isort ─────────────────────────────────────────────────────────

func TestReduceBlackGroupsByDirectory(t *testing.T) {
	raw := "would reformat /p/src/pkg/mod1.py\n" +
		"would reformat /p/src/pkg/mod0.py\n" +
		"would reformat /p/src/pkg/mod2.py\n" +
		"\nOh no! 💥 💔 💥\n3 files would be reformatted.\n"
	res := ReduceForTest("black", []byte(raw))
	if !strings.Contains(res.Text, "/p/src/pkg/ mod1.py mod0.py mod2.py") {
		t.Fatalf("black group wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "3 files would be reformatted.") {
		t.Fatalf("black footer dropped:\n%s", res.Text)
	}
	for i := 0; i < 3; i++ {
		if !strings.Contains(res.Text, fmt.Sprintf("mod%d.py", i)) {
			t.Fatalf("file dropped: mod%d.py", i)
		}
	}
}

func TestReduceIsortGroupsByDirectory(t *testing.T) {
	raw := "ERROR: /p/src2/m2.py Imports are incorrectly sorted and/or formatted.\n" +
		"ERROR: /p/src2/m1.py Imports are incorrectly sorted and/or formatted.\n" +
		"ERROR: /p/src2/m0.py Imports are incorrectly sorted and/or formatted.\n"
	res := ReduceForTest("isort", []byte(raw))
	if !strings.Contains(res.Text, "/p/src2/ m2.py m1.py m0.py") {
		t.Fatalf("isort group wrong:\n%s", res.Text)
	}
}

// A path containing a space must survive whole. A non-greedy "(.+?)" capture
// would stop at the first space and silently produce a wrong path, which the
// reader cannot tell from a correct one.
// A name containing a space cannot be written back into the space-delimited
// "dir/ name name" line, so the reducer must refuse rather than emit an
// ambiguous list a reader could misread as two files. Refusing passes the raw
// output through unchanged, which is always correct.
func TestReduceIsortRefusesANameWithASpace(t *testing.T) {
	raw := "ERROR: /tmp/is/has space.py Imports are incorrectly sorted and/or formatted.\n" +
		"ERROR: /tmp/is/x.py Imports are incorrectly sorted and/or formatted.\n"
	res := ReduceForTest("isort", []byte(raw))
	if res.Text != "" {
		t.Fatalf("a name with a space must make the reducer refuse, got:\n%s", res.Text)
	}
}

// A name with no space regroups exactly, so the refusal is not over-broad.
func TestReduceIsortGroupsPlainNames(t *testing.T) {
	raw := "ERROR: /tmp/is/x.py Imports are incorrectly sorted and/or formatted.\n" +
		"ERROR: /tmp/is/y.py Imports are incorrectly sorted and/or formatted.\n"
	res := ReduceForTest("isort", []byte(raw))
	got := groupedNames(t, res.Text, "/tmp/is")
	if len(got) != 2 || got[0] != "x.py" || got[1] != "y.py" {
		t.Fatalf("plain names should regroup exactly, got %q:\n%s", got, res.Text)
	}
}

// groupedNames splits one "dir/ name name …" line into its names, so a test can
// assert on the exact file names rather than on substrings of the whole text.
func groupedNames(t *testing.T, text, dir string) []string {
	t.Helper()
	prefix := dir + "/"
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.Fields(strings.TrimPrefix(line, prefix))
		}
	}
	t.Fatalf("no group for %q:\n%s", dir, text)
	return nil
}

// isort's run-level "ERROR: …" lines name no file and must be kept verbatim,
// never regrouped as if they were paths.
func TestReduceIsortKeepsRunLevelErrors(t *testing.T) {
	raw := "ERROR: /p/a.py Imports are incorrectly sorted and/or formatted.\n" +
		"ERROR: it is dangerous to operate recursively on \"/\"\n" +
		"ERROR: use --allow-root to override this failsafe\n"
	res := ReduceForTest("isort", []byte(raw))
	if !strings.Contains(res.Text, "/p/ a.py") {
		t.Fatalf("the file group is missing:\n%s", res.Text)
	}
	for _, needle := range []string{
		`ERROR: it is dangerous to operate recursively on "/"`,
		"ERROR: use --allow-root to override this failsafe",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("run-level error dropped: %q\n%s", needle, res.Text)
		}
	}
	// The run-level lines must not be turned into a bogus directory group.
	if strings.Contains(res.Text, "./ it use") || strings.Contains(res.Text, "./ ") {
		t.Fatalf("run-level errors were regrouped as paths:\n%s", res.Text)
	}
}

func TestPlanBlackIsort(t *testing.T) {
	if p, ok := Analyze([]string{"black", "--check", "src"}); !ok || p.Name != "black" {
		t.Fatalf("black --check plan: %v %q", ok, p.Name)
	}
	if p, ok := Analyze([]string{"isort", "--check-only", "src"}); !ok || p.Name != "isort" {
		t.Fatalf("isort --check-only plan: %v %q", ok, p.Name)
	}
	// A rewriting run must never be claimed.
	if _, ok := Analyze([]string{"black", "src"}); ok {
		t.Fatal("bare black must not be claimed")
	}
	if _, ok := Analyze([]string{"isort", "src"}); ok {
		t.Fatal("bare isort must not be claimed")
	}
	if _, ok := Analyze([]string{"black", "--diff", "src"}); ok {
		t.Fatal("black --diff must not be claimed")
	}
}
