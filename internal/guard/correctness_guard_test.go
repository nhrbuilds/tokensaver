package guard

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// TestGuardIdentityNeverHides checks that returning the original text always
// passes the guard, including text that begins with a compact-view header.
func TestGuardIdentityNeverHides(t *testing.T) {
	inputs := []string{
		"",
		"all good\n",
		"error: boom\n",
		"\x00\xff\xfe binary error\n",
		"error: e\u0301clair 日本語 🚀\n",
		"error: boom\r\nfatal: crash\r\n",
		"error: a\rerror: b\r",
		PathsHeader + "a/b\n",
		PathsHeader + "a/ b\n",
		SearchHeader + "a.go\n1:x\n",
		FindingsPrefix + "]\n/x\n[findings]\nerror: boom\n",
		"x.c:1:2: error: missing\n",
		"--- FAIL: TestX (0.00s)\n",
		"\x1b[31merror: red\x1b[0m\n",
		string(bytes.Repeat([]byte("line error\n"), 100)),
	}
	for _, in := range inputs {
		raw := []byte(in)
		if Hides(raw, raw) {
			t.Errorf("Hides(raw, raw) = true for %q", in)
		}
		if !slices.Equal(DiagnosticLines(raw), DiagnosticLines(raw)) {
			t.Errorf("DiagnosticLines unstable for %q", in)
		}
		_ = HasDiagnostic(raw)
	}
}

// TestGuardMutationDetection checks that changing a diagnostic detail in a
// valid reduced view makes the guard reject that view.
func TestGuardMutationDetection(t *testing.T) {
	ccRaw := strings.Repeat("x.c:1:2: error: missing\n", 3)
	cases := []struct {
		name, raw, good, bad string
	}{
		{
			"stylish rule",
			"/a.js\n  2:1  error  bad value  some-rule\n✖ 1 problem (1 error, 0 warning)\n",
			"/a.js\n  2:1  error  bad value  some-rule\n✖ 1 problem (1 error, 0 warning)",
			"/a.js\n  2:1  error  bad value  other-rule\n✖ 1 problem (1 error, 0 warning)",
		},
		{
			"folded column",
			"x.c:1:2: error: missing\nx.c:5:2: error: missing\nx.c:9:2: error: missing\n",
			"x.c:1-9: error: missing  (×3) [col 2] [step 4]",
			"x.c:1-9: error: missing  (×3) [col 3] [step 4]",
		},
		{
			"same-line count",
			ccRaw,
			"x.c:1:2: error: missing  (×3)",
			"x.c:1:2: error: missing  (×4)",
		},
		{
			"mypy folded code",
			"a.py:1:2: error: bad type  [return-value]\na.py:2:2: error: bad type  [return-value]\nFound 2 errors in 1 file\n",
			"a.py:1:2,2:2: error: bad type  [return-value]\nFound 2 errors in 1 file",
			"a.py:1:2,2:2: error: bad type  [assignment]\nFound 2 errors in 1 file",
		},
		{
			"mypy pretty wrapped",
			"a.py:1:2: error: bad type \n[return-value]\n    x = 1\n    ^\nFound 1 error in 1 file\n",
			"a.py:1:2: error: bad type  [return-value]\nFound 1 error in 1 file",
			"a.py:1:2: error: bad type  [assignment]\nFound 1 error in 1 file",
		},
		{
			"paths group",
			PathsHeader + "a/ b\n",
			PathsHeader + "a/ b\n",
			PathsHeader + "a/ c\n",
		},
		{
			"search group",
			"a.go:1:foo\na.go:2:bar\n",
			SearchHeader + "a.go\n1:foo\n2:bar",
			SearchHeader + "a.go\n1:foo\n3:bar",
		},
		{
			"findings group",
			"/x/a0.go\nerror: A\n\n/x/a1.go\nerror: A\n\n/x/a2.go\nerror: A\n\n/x/a3.go\nerror: A\n\n/x/a4.go\nerror: A\n\n/x/a5.go\nerror: A\n\n/x/a6.go\nerror: A\n\n/x/a7.go\nerror: A",
			FindingsPrefix + "]\n/x/a0.go\n/x/a1.go\n/x/a2.go\n/x/a3.go\n/x/a4.go\n/x/a5.go\n/x/a6.go\n/x/a7.go\n[findings]\nerror: A",
			FindingsPrefix + "]\n/x/a0.go\n/x/a1.go\n/x/a2.go\n/x/a3.go\n/x/a4.go\n/x/a5.go\n/x/a6.go\n/x/a7.go\n[findings]\nerror: B",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if Hides([]byte(c.raw), []byte(c.good)) {
				t.Fatalf("valid view rejected")
			}
			if !Hides([]byte(c.raw), []byte(c.bad)) {
				t.Fatalf("mutated view accepted")
			}
		})
	}
}

func TestSameMypyVerifier(t *testing.T) {
	raw := []byte("a.py:1:2: error: bad type  [return-value]\nFound 1 error in 1 file\n")
	if !SameMypy(raw, raw) {
		t.Fatal("identity mypy view rejected")
	}
	folded := []byte("a.py:1:2: error: bad type  [return-value]\nFound 1 error in 1 file")
	if !SameMypy(raw, folded) {
		t.Fatal("unfolded mypy view rejected")
	}
	prettyRaw := []byte("a.py:1:2: error: wrapped message\n[return-value]\n    x = 1\n    ^\n")
	if !SameMypy(prettyRaw, []byte("a.py:1:2: error: wrapped message  [return-value]")) {
		t.Fatal("pretty wrapped view rejected")
	}
	for _, bad := range [][]byte{
		[]byte("a.py:1:2: error: changed type  [return-value]\nFound 1 error in 1 file"),
		[]byte("a.py:1:3: error: bad type  [return-value]\nFound 1 error in 1 file"),
		[]byte("a.py:1:2: error: bad type  [assignment]\nFound 1 error in 1 file"),
		[]byte("a.py:1:2: error: bad type\nFound 1 error in 1 file"),
	} {
		if SameMypy(raw, bad) {
			t.Errorf("corrupt mypy view accepted: %q", bad)
		}
	}
}

func TestGuardMalformedUnicodeEncoding(t *testing.T) {
	inputs := [][]byte{
		nil,
		{0, 1, 2, 0xff, 0xfe, '\n'},
		[]byte("\xef\xbb\xbferror: bom\n"),
		[]byte("error: e\u0301clair 日本語 🚀\n"),
		[]byte("error: boom\r\nerror: crash\r\n"),
		[]byte("error: lone\rcarriage\r"),
		[]byte("\x1b[31m\x1b[1;31merror: repeated\x1b[0m\x1b[0m\n"),
		[]byte("error: \x1b[31incomplete escape\n"),
	}
	for _, raw := range inputs {
		if Hides(raw, raw) {
			t.Errorf("Hides(raw, raw) = true for %q", raw)
		}
		_ = HasDiagnostic(raw)
		_ = DiagnosticLines(raw)
		_ = Hides(raw, nil)
	}
}
