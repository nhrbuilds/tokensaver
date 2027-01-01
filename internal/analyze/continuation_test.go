package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// An indented line under a diagnostic belongs to it. Folding the diagnostic
// into an earlier one must not leave that line under a different diagnostic.
func TestFoldingKeepsContinuationLinesWithTheirDiagnostic(t *testing.T) {
	grouped := func(header, format string) func(int, string) string {
		return func(line int, msg string) string {
			return fmt.Sprintf(format, line, msg)
		}
	}
	flat := func(format string) func(int, string) string {
		return func(line int, msg string) string { return fmt.Sprintf(format, line, msg) }
	}
	cases := []struct {
		name           string
		reduce         func([]byte) Result
		header, footer string
		diag           func(int, string) string
	}{
		{"go build", reduceGoBuild, "# example.test/pkg", "", flat("./alpha.go:%d:2: %s")},
		{"go vet", reduceGoVet, "# example.test/pkg", "", flat("vet: ./alpha.go:%d:2: %s")},
		{"tsc", reduceTsc, "", "", flat("src/alpha.ts(%d,2): error TS2322: %s")},
		{"dotnet", reduceDotnetBuild, "", "", flat("/src/Alpha.cs(%d,2): error CS0029: %s")},
		{"cc", reduceCC, "", "", flat("alpha.c:%d:2: error: %s")},
		{"make", reduceMake, "", "", flat("alpha.c:%d:2: error: %s")},
		{"flake8", reduceFlake8, "", "", flat("alpha.py:%d:2: E501 %s")},
		{"staticcheck", reduceStaticcheckText, "", "", flat("alpha.go:%d:2: %s (SA4006)")},
		{"swift", reduceSwift, "", "", flat("/src/Alpha.swift:%d:2: error: %s")},
		{"maven", reduceMaven, "[ERROR] COMPILATION ERROR : ", "", flat("[ERROR] /src/Alpha.java:[%d,2] %s")},
		{"yamllint", reduceYamllint, "alpha.yaml", "", grouped("", "  %d:2       error    %s  (colons)")},
		{"stylelint", reduceStylelint, "alpha.css", "", grouped("", "  %d:2  ✖  %s   block-no-empty")},
	}
	// eslint returns any such report raw, so it needs no case here.
	// The first two diagnostics of each shape repeat one message, so the
	// second folds into the first unless something holds it back.
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lines := []string{}
			if c.header != "" {
				lines = append(lines, c.header)
			}
			lines = append(lines,
				c.diag(31, "mismatched value"), "    detail for first",
				c.diag(77, "another problem"), "    detail for middle",
				c.diag(32, "mismatched value"), "    detail for second")
			for i := range 29 {
				lines = append(lines, c.diag(200+i, "repeated filler diagnostic"))
			}
			if c.footer != "" {
				lines = append(lines, c.footer)
			}
			raw := strings.Join(lines, "\n") + "\n"
			res := c.reduce([]byte(raw))
			if res.Text == "" {
				t.Fatal("not reduced, so the case tests nothing")
			}
			view := strings.Split(res.Text, "\n")
			for detail, want := range map[string]string{"first": "31", "middle": "77", "second": "32"} {
				owner, found := "", false
				for _, line := range view {
					if strings.TrimSpace(line) == "detail for "+detail {
						found = true
						break
					}
					if !strings.HasPrefix(strings.TrimSpace(line), "detail for ") {
						owner = line
					}
				}
				if !found {
					t.Errorf("%q lost:\n%s", "detail for "+detail, res.Text)
				} else if !strings.Contains(owner, want) || strings.Contains(owner, "(×") {
					t.Errorf("detail for %s reads as belonging to %q, want line %s:\n%s", detail, owner, want, res.Text)
				}
			}
		})
	}
}

// Go type errors that repeat with the same have/want lines still fold, and the
// lines are written once under the folded diagnostic.
func TestGoBuildFoldsEqualContinuationLines(t *testing.T) {
	raw := "# example.test/pkg\n"
	for line := 10; line < 14; line++ {
		raw += fmt.Sprintf("./alpha.go:%d:7: not enough arguments in call to send\n\thave (int)\n\twant (int, string)\n", line)
	}
	want := "# example.test/pkg\n./alpha.go:10-13: not enough arguments in call to send  (×4) [col 7]\n\thave (int)\n\twant (int, string)"
	if got := reduceGoBuild([]byte(raw)).Text; got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// An indented position under a Go diagnostic is part of it, not a finding of
// its own to be folded elsewhere.
func TestGoBuildKeepsIndentedPositionUnderItsDiagnostic(t *testing.T) {
	raw := "# example.test/pkg\n"
	for line := 20; line < 24; line++ {
		raw += fmt.Sprintf("./alpha.go:%d:6: name%d redeclared in this block\n\t./beta.go:3:6: other declaration\n", line, line)
	}
	for line := 40; line < 48; line++ {
		raw += fmt.Sprintf("./alpha.go:%d:6: undefined: missing\n", line)
	}
	got := reduceGoBuild([]byte(raw)).Text
	for line := 20; line < 24; line++ {
		block := fmt.Sprintf("./alpha.go:%d:6: name%d redeclared in this block\n\t./beta.go:3:6: other declaration\n", line, line)
		if !strings.Contains(got, block) {
			t.Errorf("missing %q in:\n%s", block, got)
		}
	}
}

// The verdict line is a result, not download noise.
func TestMavenKeepsBuildVerdict(t *testing.T) {
	raw := "[INFO] Downloading from central: https://repo.example.test/a.pom\n" +
		"[ERROR] COMPILATION ERROR : \n" +
		"[ERROR] /src/Alpha.java:[5,2] cannot find symbol\n" +
		"[INFO] BUILD FAILURE\n"
	got := reduceMaven([]byte(raw)).Text
	if !strings.Contains(got, "BUILD FAILURE") {
		t.Fatalf("verdict dropped:\n%s", got)
	}
	// The guard accepts the view, and rejects one that states another verdict.
	if !guard.SameMaven([]byte(raw), []byte(got)) {
		t.Fatalf("guard rejects the view:\n%s", got)
	}
	if guard.SameMaven([]byte(raw), []byte(strings.ReplaceAll(got, "BUILD FAILURE", "BUILD SUCCESS"))) {
		t.Fatal("guard accepts an invented verdict")
	}
}
