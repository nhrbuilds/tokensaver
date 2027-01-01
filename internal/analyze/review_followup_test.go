package analyze

import (
	"strings"
	"testing"
)

func TestRubocopKeepsMessagesAfterAnOffenseWithoutCaret(t *testing.T) {
	raw := strings.Join([]string{
		"a.rb:1:1: W: Lint/X: Bad thing.",
		"An error occurred while Lint/Y cop was inspecting a.rb:1:1.",
		"a.rb:2:1: W: Lint/X: Bad thing.",
		"Warning: unrecognized cop Foo/Bar found in .rubocop.yml",
		"a.rb:3:1: W: Lint/X: Bad thing.",
		"x = 1",
		"^",
		"",
		"1 file inspected, 3 offenses detected",
	}, "\n")
	got := reduceRubocop([]byte(raw)).Text
	for _, want := range []string{
		"An error occurred while Lint/Y cop was inspecting a.rb:1:1.",
		"Warning: unrecognized cop Foo/Bar found in .rubocop.yml",
		"[1 source excerpts omitted]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestMavenKeepsCompilerWarningsAndCountsTheRest(t *testing.T) {
	raw := strings.Join([]string{
		"[WARNING] Parameter 'x' is deprecated",
		"[INFO] -------------------------------------------------------------",
		"[WARNING] COMPILATION WARNING : ",
		"[INFO] -------------------------------------------------------------",
		"[WARNING] /w/A.java:[3,16] sun.misc.Unsafe is internal proprietary API",
		"[WARNING] /w/A.java:[3,16] sun.misc.Unsafe is internal proprietary API",
		"[WARNING] bootstrap class path not set",
		"[INFO] 3 warnings",
		"[WARNING] /w/B.java:[9,1] [deprecation] old() in C has been deprecated",
		"[WARNING]   symbol: method old()",
		"[WARNING] ",
		"[WARNING] Some plugin advice",
		"[ERROR] /w/C.java:[1,1] cannot find symbol",
		"[INFO] BUILD FAILURE",
	}, "\n")
	got := reduceMaven([]byte(raw)).Text
	for _, want := range []string{
		"[WARNING] /w/A.java:[3,16] sun.misc.Unsafe is internal proprietary API  (×2)\n",
		"[WARNING] bootstrap class path not set\n",
		"[WARNING] /w/B.java:[9,1] [deprecation] old() in C has been deprecated\n[WARNING]   symbol: method old()\n",
		"[2 other Maven warning lines omitted]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
