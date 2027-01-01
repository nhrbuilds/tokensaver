package analyze

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// planPhpunit recognizes "phpunit" (and "vendor/bin/phpunit") and asks for a
// JUnit XML report in a temporary file. The console keeps its own progress
// output, which recall stores; the report gives the exact failures.
func planPhpunit(argv []string) (Plan, bool) {
	i := phpunitIndex(argv)
	if i < 0 {
		return Plan{}, false
	}
	// A user-chosen log destination is honored: parse the captured output,
	// where their report may appear.
	if hasFlag(argv, "--log-junit") {
		return Plan{Name: "phpunit", Argv: argv, Reduce: reducePhpunitXML}, true
	}
	out := insertArg(argv, i+1, "--log-junit")
	out = insertArg(out, i+2, ReportArg)
	return Plan{Name: "phpunit", Argv: out, ReportFile: true, Reduce: reducePhpunitXML}, true
}

// phpunitIndex finds the phpunit command word at the start of argv or after a
// "php" interpreter.
func phpunitIndex(argv []string) int {
	base := baseName(argv[0])
	if base == "phpunit" || base == "phpunit.phar" {
		return 0
	}
	if base == "php" && len(argv) >= 2 {
		if b := baseName(argv[1]); b == "phpunit" || b == "phpunit.phar" {
			return 1
		}
	}
	return -1
}

// junitTestSuites is the JUnit XML shape phpunit writes. A test case may hold a
// failure, an error or a skipped element, each carrying the message text.
type junitTestSuites struct {
	Suites []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name   string       `xml:"name,attr"`
	Suites []junitSuite `xml:"testsuite"`
	Cases  []junitCase  `xml:"testcase"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	Class     string        `xml:"class,attr"`
	ClassName string        `xml:"classname,attr"`
	File      string        `xml:"file,attr"`
	Line      int           `xml:"line,attr"`
	Skipped   *junitProblem `xml:"skipped"`
	Failure   *junitProblem `xml:"failure"`
	Error     *junitProblem `xml:"error"`
}

type junitProblem struct {
	Type    string `xml:"type,attr"`
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

// reducePhpunitXML parses a phpunit JUnit report. Passing cases collapse to a
// count; every failure, error and skip keeps its name, location and full message.
func reducePhpunitXML(raw []byte) Result {
	// The report may be preceded by nothing, but guard against console text
	// captured instead of a file: only a "<testsuites" root is accepted.
	i := strings.Index(string(raw), "<testsuites")
	if i < 0 {
		return Result{}
	}
	var suites junitTestSuites
	if xml.Unmarshal(raw[i:], &suites) != nil {
		return Result{}
	}
	var cases []junitCase
	collectJUnitCases(suites.Suites, &cases)
	if len(cases) == 0 {
		return Result{}
	}

	passed, failed, skipped := 0, 0, 0
	var b strings.Builder
	var details []string
	for _, c := range cases {
		if c.Failure == nil && c.Error == nil {
			if c.Skipped != nil {
				skipped++
				details = append(details, skippedCase(c))
				continue
			}
			passed++
			continue
		}
		failed++
		name := c.Name
		if c.ClassName != "" {
			name = c.ClassName + "::" + c.Name
		}
		loc := c.File
		if c.Line > 0 {
			loc = fmt.Sprintf("%s:%d", c.File, c.Line)
		}
		var d strings.Builder
		fmt.Fprintf(&d, "  [FAIL] %s (%s)\n", name, loc)
		problem := firstNonNil(c.Failure, c.Error)
		if msg := strings.TrimSpace(problem.Message); msg != "" && !strings.Contains(problem.Text, msg) {
			fmt.Fprintf(&d, "    %s\n", msg)
		}
		// phpunit repeats the test name on the first line of the text; the
		// header already carries it, so drop that line.
		for _, l := range strings.Split(strings.TrimRight(problem.Text, "\n"), "\n") {
			t := strings.TrimRight(l, " \t")
			if t == "" || strings.HasPrefix(t, name+"::"+c.Name) || t == name {
				continue
			}
			fmt.Fprintf(&d, "    %s\n", t)
		}
		details = append(details, strings.TrimRight(d.String(), "\n"))
	}
	fmt.Fprintf(&b, "phpunit: %d passed, %d failed", passed, failed)
	if skipped > 0 {
		fmt.Fprintf(&b, ", %d skipped", skipped)
	}
	b.WriteByte('\n')
	if len(details) > 0 {
		b.WriteByte('\n')
		b.WriteString(strings.Join(details, "\n"))
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	return Result{Text: text, Cut: failed > 0 || passed > 1, Clean: failed == 0}
}

// skippedCase names a case that did not run, where it is and why.
func skippedCase(c junitCase) string {
	name := c.Name
	if class := firstNonEmpty(c.ClassName, c.Class); class != "" {
		name = class + "::" + c.Name
	}
	out := "  [SKIP] " + name
	if c.File != "" {
		out += fmt.Sprintf(" (%s:%d)", c.File, c.Line)
	}
	for _, reason := range []string{c.Skipped.Message, c.Skipped.Text} {
		for _, l := range strings.Split(strings.TrimSpace(reason), "\n") {
			if t := strings.TrimSpace(l); t != "" {
				out += "\n    " + t
			}
		}
	}
	return out
}

func collectJUnitCases(suites []junitSuite, out *[]junitCase) {
	for _, s := range suites {
		*out = append(*out, s.Cases...)
		collectJUnitCases(s.Suites, out)
	}
}

func firstNonNil(a, b *junitProblem) *junitProblem {
	if a != nil {
		return a
	}
	return b
}
