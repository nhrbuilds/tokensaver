package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// ── markdownlint ──────────────────────────────────────────────────────────

func TestReduceMarkdownlintKeepsEveryFinding(t *testing.T) {
	raw := "doc1.md:3:81 error MD013/line-length Line length [Expected: 80; Actual: 106]\n" +
		"doc1.md:5:1 error MD018/no-missing-space-atx No space after hash on atx style heading [Context: \"##X\"]\n" +
		"doc2.md:1 error MD041/first-line-heading First line in a file should be a top-level heading\n"
	res := ReduceForTest("markdownlint", []byte(raw))
	for _, needle := range []string{
		"doc1.md:3:81: error MD013: Line length",
		"doc1.md:5:1: error MD018: No space after hash on atx style heading",
		"doc2.md:1: error MD041: First line in a file should be a top-level heading",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("markdownlint summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceMarkdownlintFoldsRepeats(t *testing.T) {
	// Repeats within one file fold; the file is part of the identity, so the
	// same message in another file stays its own line.
	var b strings.Builder
	for i := 3; i <= 42; i++ {
		fmt.Fprintf(&b, "doc1.md:%d:81 error MD013/line-length Line length [Expected: 80; Actual: 106]\n", i)
	}
	res := ReduceForTest("markdownlint", []byte(b.String()))
	if !strings.Contains(res.Text, "MD013: Line length") || !strings.Contains(res.Text, "(×40)") {
		t.Fatalf("markdownlint repeats not folded:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "doc1.md:3-42") {
		t.Fatalf("folded range wrong:\n%s", res.Text)
	}
}

func TestReduceMarkdownlintRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "doc.md:1:1 some problem\n"} {
		if r := ReduceForTest("markdownlint", []byte(in)); r.Text != "" {
			t.Fatalf("foreign markdownlint input claimed: %q", r.Text)
		}
	}
}

func TestPlanMarkdownlint(t *testing.T) {
	if p, ok := Analyze([]string{"markdownlint", "docs"}); !ok || p.Name != "markdownlint" {
		t.Fatalf("markdownlint plan: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"markdownlint", "--json", "docs"}); ok {
		t.Fatal("a user-chosen JSON format must not be claimed")
	}
}

// ── hadolint ──────────────────────────────────────────────────────────────

func TestReduceHadolintKeepsEveryFinding(t *testing.T) {
	raw := "Dockerfile:1 DL3006 \x1b[1m\x1b[93mwarning\x1b[0m: Always tag the version of an image explicitly\n" +
		"Dockerfile:3 DL3059 \x1b[92minfo\x1b[0m: Multiple consecutive `RUN` instructions. Consider consolidation.\n"
	res := ReduceForTest("hadolint", []byte(raw))
	for _, needle := range []string{
		"Dockerfile:1: error DL3006: Always tag the version of an image explicitly",
		"Dockerfile:3: error DL3059: Multiple consecutive `RUN` instructions. Consider consolidation.",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("hadolint summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceHadolintFoldsRepeats(t *testing.T) {
	// Repeats within one file fold; the file is part of the identity.
	var b strings.Builder
	for i := 3; i <= 62; i++ {
		fmt.Fprintf(&b, "Dockerfile:%d DL3008 warn: Pin versions in apt get install.\n", i)
	}
	res := ReduceForTest("hadolint", []byte(b.String()))
	if !strings.Contains(res.Text, "DL3008: Pin versions in apt get install.") || !strings.Contains(res.Text, "(×60)") {
		t.Fatalf("hadolint repeats not folded:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "Dockerfile:3-62") {
		t.Fatalf("folded range wrong:\n%s", res.Text)
	}
}

func TestReduceHadolintRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "Dockerfile:1 plain text\n"} {
		if r := ReduceForTest("hadolint", []byte(in)); r.Text != "" {
			t.Fatalf("foreign hadolint input claimed: %q", r.Text)
		}
	}
}

func TestPlanHadolint(t *testing.T) {
	if p, ok := Analyze([]string{"hadolint", "Dockerfile"}); !ok || p.Name != "hadolint" {
		t.Fatalf("hadolint plan: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"hadolint", "-f", "json", "Dockerfile"}); ok {
		t.Fatal("a user-chosen JSON format must not be claimed")
	}
}

// ── yamllint ──────────────────────────────────────────────────────────────

func TestReduceYamllintKeepsEveryFinding(t *testing.T) {
	raw := "bad.yaml\n" +
		"  1:1       warning  missing document start \"---\"  (document-start)\n" +
		"  1:6       error    too many spaces after colon  (colons)\n" +
		"  7:1       error    duplication of key \"dup\" in mapping  (key-duplicates)\n"
	res := ReduceForTest("yamllint", []byte(raw))
	for _, needle := range []string{
		"bad.yaml:1:1: error document-start: missing document start \"---\"",
		"bad.yaml:1:6: error colons: too many spaces after colon",
		"bad.yaml:7:1: error key-duplicates: duplication of key \"dup\" in mapping",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("yamllint summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceYamllintFoldsRepeats(t *testing.T) {
	var b strings.Builder
	b.WriteString("m0.yaml\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "  %d:7       error    too many spaces after colon  (colons)\n", i)
	}
	res := ReduceForTest("yamllint", []byte(b.String()))
	if !strings.Contains(res.Text, "m0.yaml:1-20: error colons: too many spaces after colon") ||
		!strings.Contains(res.Text, "(×20)") {
		t.Fatalf("yamllint repeats not folded:\n%s", res.Text)
	}
}

// yamllint lints a file by name regardless of extension, so a .conf header is
// not in the allow-list; its findings must stay verbatim under their own header
// rather than inheriting the previous file's name.
func TestReduceYamllintNeverMisattributesAnUnknownHeader(t *testing.T) {
	// The two findings are identical apart from their file, so folding them
	// together would show "(×2)" under the first file — the wrong-file failure.
	raw := "a.yaml\n" +
		"  1:4       error    too many spaces after colon  (colons)\n" +
		"\nb.conf\n" +
		"  1:4       error    too many spaces after colon  (colons)\n"
	res := ReduceForTest("yamllint", []byte(raw))
	if strings.Contains(res.Text, "(×2)") {
		t.Fatalf("the second file's finding was folded into the first:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a.yaml:1:4: error colons") {
		t.Fatalf("the known file's finding was lost:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "b.conf") || !strings.Contains(res.Text, "too many spaces after colon") {
		t.Fatalf("the unknown header's finding was dropped:\n%s", res.Text)
	}
}

func TestReduceYamllintRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "  1:1 error something\n"} {
		if r := ReduceForTest("yamllint", []byte(in)); r.Text != "" {
			t.Fatalf("foreign yamllint input claimed: %q", r.Text)
		}
	}
}

func TestPlanYamllint(t *testing.T) {
	if p, ok := Analyze([]string{"yamllint", "dir"}); !ok || p.Name != "yamllint" {
		t.Fatalf("yamllint plan: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"yamllint", "-f", "parsable", "dir"}); ok {
		t.Fatal("a user-chosen format must not be claimed")
	}
}

// ── stylelint ─────────────────────────────────────────────────────────────

func TestReduceStylelintKeepsEveryFinding(t *testing.T) {
	raw := "\na.css\n" +
		"  3:10  ✖  Expected \"0px 0px 0px 0px\" to be \"0px\"  shorthand-property-no-redundant-values\n" +
		"  3:11  ✖  Disallowed unit                         length-zero-no-unit\n" +
		"\n✖ 5 problems (5 errors, 0 warnings)\n"
	res := ReduceForTest("stylelint", []byte(raw))
	// The aligned whitespace between message and rule is normalized away.
	if !strings.Contains(res.Text, "a.css:3:10: error shorthand-property-no-redundant-values: Expected \"0px 0px 0px 0px\" to be \"0px\"") {
		t.Fatalf("stylelint first finding wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a.css:3:11: error length-zero-no-unit: Disallowed unit") {
		t.Fatalf("stylelint second finding wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "5 problems (5 errors, 0 warnings)") {
		t.Fatalf("stylelint summary dropped:\n%s", res.Text)
	}
}

// A finding under a header the extension list does not name must never be
// attributed to the previous file: stylelint accepts .pcss/.styl and others, so
// the header is only a heuristic and an unmatched line ends the block.
func TestReduceStylelintNeverMisattributesAnUnknownHeader(t *testing.T) {
	raw := "a.css\n" +
		"  2:14  ✖  Disallowed unit  length-zero-no-unit\n" +
		"\nb.weird\n" +
		"  9:1  ✖  Invalid hex  color-no-invalid-hex\n"
	res := ReduceForTest("stylelint", []byte(raw))
	if strings.Contains(res.Text, "a.css:9:1") || strings.Contains(res.Text, "a.css:9") {
		t.Fatalf("a finding under an unknown header was attributed to the previous file:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a.css:2:14") {
		t.Fatalf("the known file's finding was lost:\n%s", res.Text)
	}
	// The unknown file's finding is kept verbatim, under its own header.
	if !strings.Contains(res.Text, "b.weird") || !strings.Contains(res.Text, "Invalid hex") {
		t.Fatalf("the unknown file's finding was dropped:\n%s", res.Text)
	}
}

// A finding with no header at all must be kept verbatim, never labelled with a
// stand-in file name the reader never wrote.
func TestReduceStylelintKeepsAnUnheadedFindingVerbatim(t *testing.T) {
	raw := "  12:3  ✖  boom  length-zero-no-unit\n  13:4  ✖  boom2  color-no-invalid-hex\n"
	res := ReduceForTest("stylelint", []byte(raw))
	if strings.Contains(res.Text, "stylelint:12") || strings.Contains(res.Text, "stylelint:13") {
		t.Fatalf("a stand-in file name was fabricated:\n%s", res.Text)
	}
}

// The styling syntaxes stylelint lints out of the box are recognized headers,
// so their findings fold as usual.
func TestReduceStylelintRecognizesItsSyntaxes(t *testing.T) {
	for _, ext := range []string{"css", "scss", "sass", "less", "sss", "pcss", "postcss", "styl", "htm", "html", "astro", "mdx", "vue", "svelte"} {
		raw := fmt.Sprintf("x.%s\n  1:2  ✖  boom  length-zero-no-unit\n", ext)
		res := ReduceForTest("stylelint", []byte(raw))
		want := fmt.Sprintf("x.%s:1:2: error length-zero-no-unit: boom", ext)
		if !strings.Contains(res.Text, want) {
			t.Fatalf(".%s not recognized as a header, want %q got:\n%s", ext, want, res.Text)
		}
	}
}

func TestReduceStylelintRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "  3:10 plain line\n"} {
		if r := ReduceForTest("stylelint", []byte(in)); r.Text != "" {
			t.Fatalf("foreign stylelint input claimed: %q", r.Text)
		}
	}
}

func TestPlanStylelint(t *testing.T) {
	if p, ok := Analyze([]string{"stylelint", "src"}); !ok || p.Name != "stylelint" {
		t.Fatalf("stylelint plan: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"stylelint", "--formatter", "json", "src"}); ok {
		t.Fatal("a user-chosen formatter must not be claimed")
	}
}
