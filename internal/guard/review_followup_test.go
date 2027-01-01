package guard

import (
	"strings"
	"testing"
)

func TestSameMavenChecksWarnings(t *testing.T) {
	raw := []byte(strings.Join([]string{
		"[WARNING] /w/A.java:[3,16] deprecated",
		"[WARNING] /w/A.java:[3,16] deprecated",
		"[WARNING] Some plugin advice",
		"[WARNING] Tests run: 2, Failures: 0, Errors: 0, Skipped: 1",
		"[ERROR] /w/C.java:[1,1] cannot find symbol",
	}, "\n"))
	view := strings.Join([]string{
		"[WARNING] /w/A.java:[3,16] deprecated  (×2)",
		"[1 other Maven warning lines omitted]",
		"[WARNING] Tests run: 2, Failures: 0, Errors: 0, Skipped: 1",
		"  /w/C.java:1:1: error: cannot find symbol",
	}, "\n")
	if !SameMaven(raw, []byte(view)) {
		t.Fatal("the reducer view was rejected")
	}
	for name, bad := range map[string]string{
		"dropped warning": strings.Replace(view, "[WARNING] /w/A.java:[3,16] deprecated  (×2)\n", "", 1),
		"wrong count":     strings.Replace(view, "(×2)", "(×3)", 1),
		"wrong omitted":   strings.Replace(view, "[1 other", "[2 other", 1),
		"no omitted":      strings.Replace(view, "[1 other Maven warning lines omitted]\n", "", 1),
	} {
		if SameMaven(raw, []byte(bad)) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestSameMypyBindsExcerptsToTheirFinding(t *testing.T) {
	raw := []byte("a.py:1: error: first\n    x = 1\n    ^\na.py:2: error: second\n    y = 2\n    ^\n")
	good := "a.py:1: error: first\n      1 | x = 1\na.py:2: error: second\n      @ | y = 2"
	if !SameMypy(raw, []byte(good)) {
		t.Fatal("correct excerpts rejected")
	}
	for name, bad := range map[string]string{
		"swapped":     "a.py:1: error: first\n      1 | y = 2\na.py:2: error: second\n      2 | x = 1",
		"moved":       "a.py:1: error: first\na.py:2: error: second\n      1 | x = 1\n      2 | y = 2",
		"duplicated":  good + "\n      2 | y = 2",
		"wrong line":  "a.py:1: error: first\n      2 | x = 1\na.py:2: error: second",
		"no finding":  "      1 | x = 1\na.py:1: error: first\na.py:2: error: second",
		"wrong share": "a.py:1: error: first\n      @ | y = 2\na.py:2: error: second",
	} {
		if SameMypy(raw, []byte(bad)) {
			t.Errorf("%s accepted", name)
		}
	}
}
