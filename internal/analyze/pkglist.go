package analyze

import (
	"strings"
	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// planNpmAudit recognizes "npm audit" and collapses each vulnerability block
// to one line per advisory: the severity, the package and the title. The
// advisory URLs, the fix-available lines and the node_modules paths go to
// recall; the summary and the fix advice are kept. A machine-readable form
// the user asked for is left alone.
func planNpmAudit(argv []string) (Plan, bool) {
	i := packageManagerIndex(argv)
	if i < 0 || baseName(argv[i]) != "npm" {
		return Plan{}, false
	}
	if !hasSub(argv, i+1, "audit") || hasFlag(argv, "--json", "--parseable", "--package-lock-only") {
		return Plan{}, false
	}
	return Plan{Name: "npm-audit", Argv: argv, Reduce: reduceNpmAudit}, true
}

// auditSeverity matches the "Severity: high" line of a vulnerability block.
var auditSeverity = lazyre.New(`^Severity:\s+(\w+)`)

// auditAdvisory matches an advisory title line, which ends with the
// advisory's URL: "Regular Expression Denial of Service (ReDoS) in lodash -
// https://github.com/advisories/GHSA-…".
var auditAdvisory = lazyre.New(`^(.*\S)\s+-\s+https?://\S+$`)

// auditSummary matches the run's count line: "1 high severity vulnerability".
var auditSummary = lazyre.New(`^\d+\s+.*severity vulnerabilit(y|ies)`)

// reduceNpmAudit parses the report. The gate requires the report header, so
// "found 0 vulnerabilities" and foreign output pass through untouched.
func reduceNpmAudit(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.HasPrefix(text, "# npm audit report") {
		return Result{}
	}
	var out []string
	pkg := ""
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		t := strings.TrimSpace(l)
		switch {
		case t == "":
			pkg = ""
		case strings.HasPrefix(t, "# "):
			out = append(out, t)
		case auditSummary.MatchString(t):
			out = append(out, t)
		case strings.HasPrefix(t, "To address") || strings.HasPrefix(t, "Run "):
			out = append(out, t)
		case strings.HasPrefix(t, "npm audit fix"):
			out = append(out, "  "+t)
		default:
			// The severity line completes the one-line header of a
			// vulnerability: "high  lodash  <=4.17.23".
			if m := auditSeverity.FindStringSubmatch(t); m != nil {
				if pkg != "" {
					out = append(out, m[1]+"  "+pkg)
					pkg = ""
				}
				continue
			}
			if m := auditAdvisory.FindStringSubmatch(t); m != nil {
				out = append(out, "  "+m[1])
				continue
			}
			if strings.HasPrefix(t, "node_modules/") || strings.HasPrefix(t, "fix available") {
				continue
			}
			if pkg == "" {
				pkg = t
				continue
			}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return Result{}
	}
	view := strings.Join(out, "\n")
	if guard.Hides(raw, []byte(view)) {
		return Result{}
	}
	return Result{Text: view, Cut: true}
}

// planPipList recognizes "pip list" and "pip3 list" and collapses the
// column padding. Every package name and version is kept; only the
// alignment whitespace shrinks.
func planPipList(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "pip" && baseName(argv[0]) != "pip3" {
		return Plan{}, false
	}
	if !hasSub(argv, 1, "list") || hasFlag(argv, "--format", "-o", "--outdated", "-u", "--uptodate") {
		return Plan{}, false
	}
	return Plan{Name: "pip-list", Argv: argv, Reduce: reducePipList}, true
}

// reducePipList collapses the aligned columns to one space. The header's
// dashed separator is dropped. A name as wide as its column is separated
// from the version by a single space, so each row splits on its last
// whitespace run; a version never contains a space. Any other shape makes
// the analyzer refuse, so a different --format passes through.
func reducePipList(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	// pip's own warnings (an invalid distribution, a new version notice)
	// precede the table on stderr; they are kept and the header follows.
	i := 0
	var out []string
	for i < len(lines) && strings.HasPrefix(lines[i], "WARNING:") {
		out = append(out, strings.TrimRight(lines[i], " \t"))
		i++
	}
	if len(lines)-i < 2 || !strings.HasPrefix(lines[i], "Package") {
		return Result{}
	}
	out = append(out, "Package Version")
	for _, l := range lines[i+1:] {
		if strings.Trim(l, "- ") == "" {
			continue
		}
		t := strings.TrimRight(l, " \t")
		if !pipListRow.MatchString(t) {
			return Result{}
		}
		i := strings.LastIndexAny(t, " \t")
		out = append(out, strings.TrimRight(t[:i], " \t")+" "+t[i+1:])
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}

// pipListRow confirms a row is "name version": the version is the last
// field and starts with a digit or a letter followed by a digit, the shapes
// pip prints ("2.5.1", "0.3.0rc1").
var pipListRow = lazyre.New(`^\S+\s+\S*\d\S*$`)
