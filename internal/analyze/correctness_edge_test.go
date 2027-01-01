package analyze

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/guard"
)

func edgeSource(raw []byte, res Result) []byte {
	if res.Full != "" {
		return []byte(res.Full)
	}
	return raw
}

func edgeNoLoss(raw []byte, res Result) bool {
	if res.Text == "" {
		return true
	}
	if propFaithful(res) {
		return true
	}
	return !guard.Hides(edgeSource(raw, res), []byte(res.Text))
}

// TestCorrectnessMalformedInputs feeds truncated, garbled and binary inputs to
// every fixture family and to every reducer: no panic, stable output, and any
// claimed view must be a no-loss view.
func TestCorrectnessMalformedInputs(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		family := e.Name()
		for _, c := range loadFixtures(t, family) {
			raw := c.raw
			inputs := []struct {
				name string
				raw  []byte
			}{
				{"empty", nil},
				{"binary", []byte{0, 1, 2, 0xff, 0xfe, '\n'}},
				{"lone-cr", []byte("error: a\rerror: b\r")},
				{"cut-1", raw[:1]},
				{"cut-third", raw[:len(raw)/3]},
				{"cut-half", raw[:len(raw)/2]},
				{"cut-2third", raw[:2*len(raw)/3]},
				{"cut-last", raw[:len(raw)-1]},
			}
			for _, in := range inputs {
				res, panicked := propCall(family, in.raw)
				if panicked != nil {
					t.Fatalf("%s/%s/%s panicked: %v", family, c.name, in.name, panicked)
				}
				res2, _ := propCall(family, in.raw)
				if res != res2 {
					t.Fatalf("%s/%s/%s unstable", family, c.name, in.name)
				}
				if !edgeNoLoss(in.raw, res) {
					t.Fatalf("%s/%s/%s returned a lossy view:\nraw=%q\ntext=%q", family, c.name, in.name, in.raw, res.Text)
				}
			}
		}
	}

	// Specific malformed shapes for formats that do not have fixture families.
	malformed := []struct {
		name, family, raw string
	}{
		{"go-test cut json line", "go-test", "{\"Action\":\"run\",\"Package\":\"p\",\"Test\":\"T\""},
		{"jest cut json", "jest", "{\"numTotalTests\":2,\"testResults\":[{\"name\":\"a.js\",\"status\":\"failed\""},
		{"ruff cut json", "ruff", "[{\"code\":\"E501\",\"message\":\"x\",\"filename\":\"a.py\",\"location\":{\"row\":1"},
		{"rspec cut json", "rspec", "{\"examples\":[{\"status\":\"failed\","},
		{"phpunit unterminated xml", "phpunit", "<testsuites><testsuite name=\"s\"><testcase name=\"t\"><failure>boom"},
		{"dotnet unterminated xml", "dotnet-test", "<TestRun><Results><UnitTestResult testName=\"t\" outcome=\"Failed\">"},
		{"eslint missing summary", "eslint", "\n/w/a.js\n  1:1  error  boom  rule\n"},
		{"ansible unterminated block", "ansible", "TASK [run]\nfatal: [host]: FAILED! => {\n \"msg\": \"boom\"\n"},
		{"cargo test missing result", "cargo-test", "running 2 tests\ntest t::bad ... FAILED\n\nfailures:\n\n---- t::bad stdout ----\nthread 't::bad' panicked at src/lib.rs:8:5:\nboom\n\n"},
		{"pytest missing summary", "pytest", "=== test session starts ===\ncollected 1 item\ntest_a.py\n\n=== FAILURES ===\n___ test_bad ___\n\n    assert 1 == 2\nE   AssertionError: boom\ntest_a.py:5: AssertionError\n"},
	}
	for _, m := range malformed {
		res, panicked := propCall(m.family, []byte(m.raw))
		if panicked != nil {
			t.Fatalf("%s panicked: %v", m.name, panicked)
		}
		if !edgeNoLoss([]byte(m.raw), res) {
			t.Fatalf("%s returned a lossy view:\n%s", m.name, res.Text)
		}
	}

	// Every reducer is total on the three most hostile inputs.
	hostile := [][]byte{nil, []byte{0, 1, 2, 0xff, 0xfe, '\n'}, []byte("error: a\rerror: b\r")}
	for _, name := range ReducerNames() {
		for i, raw := range hostile {
			res, panicked := propCall(name, raw)
			if panicked != nil {
				t.Fatalf("%s hostile/%d panicked: %v", name, i, panicked)
			}
			res2, _ := propCall(name, raw)
			if res != res2 {
				t.Fatalf("%s hostile/%d unstable", name, i)
			}
			if !edgeNoLoss(raw, res) {
				t.Fatalf("%s hostile/%d returned a lossy view: %q", name, i, res.Text)
			}
		}
	}
}

// TestCorrectnessUnicodeAndEncoding checks combining marks, wide characters,
// emoji, BOM, invalid UTF-8, CRLF/LF, and valid/incomplete ANSI sequences.
func TestCorrectnessUnicodeAndEncoding(t *testing.T) {
	payloads := []struct{ name, value string }{
		{"combining", "e\u0301clair"},
		{"wide", "日本語データ"},
		{"emoji", "🚀🚀"},
	}
	builders := map[string]func(string) string{
		"cc": func(v string) string {
			return "src/" + v + ".c:3:4: error: " + v + " boom\n"
		},
		"tsc": func(v string) string {
			return "src/" + v + ".ts(3,4): error TS2322: " + v + " bad\nFound 1 error.\n"
		},
		"eslint": func(v string) string {
			return "\n/src/" + v + ".js\n  1:1  error  " + v + " boom  rule\n\n✖ 1 problem (1 error, 0 warnings)\n"
		},
		"mypy": func(v string) string {
			return "src/" + v + ".py:1: error: " + v + " boom  [c]\nFound 1 error in 1 file\n"
		},
		"go-build": func(v string) string {
			// Two repeats: a single diagnostic saves nothing and is refused.
			line := ":4: error: " + v + " boom\n"
			return "src/" + v + ".go:3" + line + "src/" + v + ".go:4" + line
		},
		"cargo-build": func(v string) string {
			return "error[E0308]: " + v + " boom\n --> src/" + v + ".rs:3:5\n  |\n3 |   x\n  |   ^ expected u8\n"
		},
		"ls-recursive": func(v string) string {
			return "./src/" + v + ":\nfile.go\n\n./node_modules:\na.js\n"
		},
		"git-status": func(v string) string {
			return "On branch main\nChanges not staged for commit:\n\tmodified:   src/" + v + ".go\n"
		},
	}
	modes := []string{"lf", "crlf", "bom", "invalid-utf8", "ansi-repeated", "ansi-incomplete"}
	for family, build := range builders {
		for _, payload := range payloads {
			for _, mode := range modes {
				raw := build(payload.value)
				switch mode {
				case "crlf":
					raw = strings.ReplaceAll(raw, "\n", "\r\n")
				case "bom":
					raw = "\ufeff" + raw
				case "invalid-utf8":
					raw = strings.ReplaceAll(raw, payload.value, payload.value+"\xff\xfe")
				case "ansi-repeated":
					raw = strings.ReplaceAll(raw, "boom", "\x1b[31m\x1b[1;31mboom\x1b[0m\x1b[0m")
					raw = strings.ReplaceAll(raw, "error", "\x1b[31merror\x1b[0m")
				case "ansi-incomplete":
					raw = strings.ReplaceAll(raw, "boom", "\x1b[31boom")
				}
				name := family + "/" + payload.name + "/" + mode
				res, panicked := propCall(family, []byte(raw))
				if panicked != nil {
					t.Fatalf("%s panicked: %v", name, panicked)
				}
				res2, _ := propCall(family, []byte(raw))
				if res != res2 {
					t.Fatalf("%s unstable", name)
				}
				if res.Text == "" {
					if mode == "lf" {
						t.Errorf("%s: valid LF input refused", name)
					}
					continue
				}
				if !strings.Contains(res.Text, payload.value) && !strings.Contains(res.Full, payload.value) {
					t.Errorf("%s: payload %q lost:\n%s", name, payload.value, res.Text)
				}
				if !strings.HasPrefix(mode, "ansi-") && !edgeNoLoss([]byte(raw), res) {
					t.Errorf("%s: guard reports loss:\nraw=%q\ntext=%q", name, raw, res.Text)
				}
			}
		}
	}
}

func pathRegrouped(text, path string) bool {
	dir, name := splitPath(path)
	if dir == "." {
		return strings.Contains(text, "./ "+path)
	}
	return strings.Contains(text, dir+"/ "+name)
}

// TestCorrectnessCrossPlatformPaths feeds Windows drive paths, UNC paths and
// mixed separators through path-bearing output of several families.
func TestCorrectnessCrossPlatformPaths(t *testing.T) {
	paths := []string{
		"C:\\src\\a.js",
		"\\\\server\\share\\a.js",
		"C:/src/dir/a.js",
		"src\\sub/a.js",
	}
	for _, p := range paths {
		goTest := fmt.Sprintf(
			"{\"Action\":\"run\",\"Package\":\"p\",\"Test\":\"T\"}\n"+
				"{\"Action\":\"output\",\"Package\":\"p\",\"Test\":\"T\",\"Output\":%s}\n"+
				"{\"Action\":\"fail\",\"Package\":\"p\",\"Test\":\"T\"}\n",
			strconv.Quote("    "+p+":12: assert failed\n"))
		samples := []struct{ family, raw string }{
			{"go-test", goTest},
			{"cc", p + ":12:3: error: boom\n"},
			{"eslint", "\n" + p + "\n  1:5  error  boom  rule\n\n✖ 1 problem (1 error, 0 warnings)\n"},
			{"cargo-build", "error[E0308]: mismatched types\n --> " + p + ":3:5\n  |\n3 |   x\n  |   ^ expected u8\n"},
			{"cargo-test", "running 1 test\ntest t::bad ... FAILED\n\nfailures:\n\n---- t::bad stdout ----\nthread 't::bad' panicked at " + p + ":8:5:\nassertion failed\n\n\ntest result: FAILED. 0 passed; 1 failed; 0 ignored\n"},
			{"ls-recursive", p + ":\nfile1.go\nfile2.go\n\n./node_modules:\na.js\nb.js\n"},
			{"tree", p + "\n├── node_modules/\n│   ├── a.js\n│   └── b.js\n└── main.go\n"},
			{"git-status", "On branch main\nChanges not staged for commit:\n\tmodified:   " + p + "\n"},
		}
		for _, s := range samples {
			name := s.family + "/" + p
			res, panicked := propCall(s.family, []byte(s.raw))
			if panicked != nil {
				t.Fatalf("%s panicked: %v", name, panicked)
			}
			if res.Text == "" {
				continue // refusal leaves the raw path untouched
			}
			if !strings.Contains(res.Text, p) && !pathRegrouped(res.Text, p) {
				t.Errorf("%s: path was fabricated or lost; got:\n%s", name, res.Text)
			}
			if !edgeNoLoss([]byte(s.raw), res) {
				t.Errorf("%s: guard reports loss:\nraw=%q\ntext=%q", name, s.raw, res.Text)
			}
			res2, _ := propCall(s.family, []byte(s.raw))
			if res != res2 {
				t.Errorf("%s: unstable", name)
			}
		}
	}
}

// TestCorrectnessLargeInputs checks multi-megabyte inputs complete promptly,
// stay roughly linear against a half-size input, and lose no diagnostics.
func TestCorrectnessLargeInputs(t *testing.T) {
	buildCC := func(n int) []byte {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "src/f%d.c:%d:12: error: incompatible conversion in expression\n", i%50, i+2)
		}
		return []byte(b.String())
	}
	buildGoBuild := func(n int) []byte {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "a/f.go:%d:14: error: cannot use value as type\n", i+4)
		}
		return []byte(b.String())
	}
	buildLs := func(n int) []byte {
		var b strings.Builder
		b.WriteString(".:\n")
		for i := 0; i < n/4; i++ {
			fmt.Fprintf(&b, "file%d.go\n", i)
		}
		b.WriteString("\n./node_modules:\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "pkg%d.js\n", i)
		}
		return []byte(b.String())
	}
	buildEslint := func(n int) []byte {
		var b strings.Builder
		b.WriteString("\n/tmp/proj/app.js\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "  %d:1  error  repeated problem in source  no-undef\n", i+1)
		}
		fmt.Fprintf(&b, "\n✖ %d problems (%d errors, 0 warnings)\n", n, n)
		return []byte(b.String())
	}
	cases := []struct {
		family  string
		scale   int
		builder func(int) []byte
	}{
		{"cc", 36000, buildCC},
		{"go-build", 50000, buildGoBuild},
		{"ls-recursive", 180000, buildLs},
		{"eslint", 45000, buildEslint},
	}
	for _, c := range cases {
		t.Run(c.family, func(t *testing.T) {
			raw := c.builder(c.scale)
			if len(raw) < 2<<20 {
				t.Fatalf("test input only %d bytes; want multi-megabyte", len(raw))
			}
			start := time.Now()
			res, panicked := propCall(c.family, raw)
			elapsed := time.Since(start)
			if panicked != nil {
				t.Fatalf("panicked: %v", panicked)
			}
			if res.Text == "" {
				t.Fatal("large valid input was refused")
			}
			if elapsed > 15*time.Second*time.Duration(raceFactor) {
				t.Fatalf("too slow: %v for %d bytes", elapsed, len(raw))
			}
			if !edgeNoLoss(raw, res) {
				t.Fatalf("guard reports loss on %d-byte input", len(raw))
			}
			// Compare against half the input to catch quadratic behaviour.
			half := c.builder(c.scale / 2)
			start = time.Now()
			halfRes, panicked := propCall(c.family, half)
			smallElapsed := time.Since(start)
			if panicked != nil {
				t.Fatalf("half input panicked: %v", panicked)
			}
			if halfRes.Text != "" && !edgeNoLoss(half, halfRes) {
				t.Fatal("guard reports loss on half-size input")
			}
			if smallElapsed > 50*time.Millisecond {
				ratio := float64(elapsed) / float64(smallElapsed)
				if ratio > 5*float64(raceFactor) {
					t.Fatalf("non-linear scaling: full=%v half=%v ratio=%.1f", elapsed, smallElapsed, ratio)
				}
			}
			t.Logf("%d bytes -> %d bytes in %v", len(raw), len(res.Text), elapsed)
		})
	}
}
