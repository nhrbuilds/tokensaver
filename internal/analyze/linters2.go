package analyze

import (
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// ── markdownlint ──────────────────────────────────────────────────────────

// planMarkdownlint recognizes markdownlint-cli and parses its text output. The
// text is compact ("file:line:col code/name message") and its --json form is
// several times larger, so no flag is injected and the console output stays the
// recall source.
func planMarkdownlint(argv []string) (Plan, bool) {
	switch baseName(argv[0]) {
	case "markdownlint", "markdownlint-cli2":
	default:
		return Plan{}, false
	}
	// A user-chosen machine format is honored but not parsed here; the reducer
	// declines and the generic path prints it.
	if hasFlag(argv, "--json", "--jsonc") {
		return Plan{}, false
	}
	return Plan{Name: "markdownlint", Argv: argv, Reduce: reduceMarkdownlint}, true
}

// markdownlintIssue matches "file:line:col error MD013/line-length message" and
// the form without a column, with an optional trailing "[Context: …]". The
// severity word between the position and the rule is required.
var markdownlintIssue = lazyre.New(`(?m)^(.+?):(\d+)(?::(\d+))? (error|warning|info) ([A-Z]+\d+)(?:/[A-Za-z0-9-]+)? (.*)$`)

// reduceMarkdownlint parses markdownlint's text. Every finding keeps its
// file:line(:col), its rule code and its message; identical findings fold into
// one line naming the line range and the count.
func reduceMarkdownlint(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !markdownlintIssue.MatchString(text) {
		return Result{}
	}
	return foldLines(raw, foldSpec{
		parse: func(line string) (diag, bool) {
			m := markdownlintIssue.FindStringSubmatch(line)
			if m == nil {
				return diag{}, false
			}
			row, _ := strconv.Atoi(m[2])
			col := 0
			if m[3] != "" {
				col, _ = strconv.Atoi(m[3])
			}
			return diag{file: m[1], line: row, col: col, sev: m[4], code: m[5], msg: m[6]}, true
		},
	})
}

// ── hadolint ──────────────────────────────────────────────────────────────

// planHadolint recognizes hadolint and parses its text output. The text is
// "path:line DLcode severity: message"; hadolint writes it to both streams, so
// the console output is the recall source. Its JSON form is larger for a large
// run, so no flag is injected.
func planHadolint(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "hadolint" {
		return Plan{}, false
	}
	if hasFlag(argv, "-f", "--format") {
		return Plan{}, false
	}
	return Plan{Name: "hadolint", Argv: argv, Reduce: reduceHadolint}, true
}

// hadolintIssue matches "path:line DL3006 warning: message". The severity word
// is wrapped in ANSI, which the caller strips first.
var hadolintIssue = lazyre.New(`(?m)^(.+?):(\d+) (DL\d+|SC\d+) ?(?:[a-z]+)?: (.*)$`)

// reduceHadolint parses hadolint's text. Every finding keeps its file:line, its
// rule code and its message; identical findings fold into one line naming the
// range and the count.
func reduceHadolint(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !hadolintIssue.MatchString(text) {
		return Result{}
	}
	return foldLines(raw, foldSpec{
		parse: func(line string) (diag, bool) {
			m := hadolintIssue.FindStringSubmatch(line)
			if m == nil {
				return diag{}, false
			}
			row, _ := strconv.Atoi(m[2])
			return diag{file: m[1], line: row, sev: "error", code: m[3], msg: m[4]}, true
		},
	})
}

// ── yamllint ──────────────────────────────────────────────────────────────

// planYamllint recognizes yamllint and parses its standard text output. The
// standard form groups findings under each file and is smaller than the
// one-line parsable form for a multi-file run, so no flag is injected.
func planYamllint(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "yamllint" {
		return Plan{}, false
	}
	if hasFlag(argv, "-f", "--format") {
		return Plan{}, false
	}
	return Plan{Name: "yamllint", Argv: argv, Reduce: reduceYamllint}, true
}

// yamllintHeader matches a bare YAML path line that heads a block of findings.
var yamllintHeader = lazyre.New(`^\S.*\.ya?ml$`)

// yamllintIssue matches "  1:6       error    too many spaces after colon  (colons)".
var yamllintIssue = lazyre.New(`^\s+(\d+):(\d+)\s+(error|warning)\s+(.*?)(?:\s+\(([a-z][a-z0-9-]*)\))?$`)

// reduceYamllint parses yamllint's standard output. Each finding keeps its
// file, line, column, severity, rule and message; identical findings fold into
// one line naming the range and the count. The file headers are dropped because
// the folded finding names the file itself. A finding is only accepted under a
// file header, so a foreign line of the same shape is not claimed.
func reduceYamllint(raw []byte) Result {
	return reduceGroupedByFile(raw, groupSpec{
		header: yamllintHeader,
		parse: func(line, file string) (diag, bool) {
			if file == "" {
				return diag{}, false
			}
			m := yamllintIssue.FindStringSubmatch(line)
			if m == nil {
				return diag{}, false
			}
			row, _ := strconv.Atoi(m[1])
			col, _ := strconv.Atoi(m[2])
			return diag{file: file, line: row, col: col, sev: "error", code: m[5], msg: strings.TrimSpace(m[4])}, true
		},
	})
}

// ── stylelint ─────────────────────────────────────────────────────────────

// planStylelint recognizes stylelint and parses its default text reporter. The
// default form groups findings under each file ("  line:col ✖ message  rule")
// and is smaller than the one-line unix form for a multi-file run, so no flag
// is injected; stylelint writes it to stderr, which the capture merges.
func planStylelint(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "stylelint" {
		return Plan{}, false
	}
	// A user-chosen formatter is honored but not parsed here.
	if hasFlag(argv, "-f", "--formatter") {
		return Plan{}, false
	}
	return Plan{Name: "stylelint", Argv: argv, Reduce: reduceStylelint}, true
}

// stylelintHeader matches a bare stylesheet path line. The listed extensions
// are the syntaxes stylelint lints out of the box; the set is not exhaustive —
// any unknown header ends the block instead (see reduceGroupedByFile), so an
// unlisted syntax is kept verbatim rather than misattributed.
var stylelintHeader = lazyre.New(`^\S.*\.(css|scss|sass|less|sss|pcss|postcss|styl|htm|html|astro|mdx|vue|svelte)$`)

// stylelintIssue matches "  3:10  ✖  message   rule-name". The marker is the
// heavy ballot X, which the ANSI strip leaves intact.
var stylelintIssue = lazyre.New(`^\s+(\d+):(\d+)\s+✖\s+(.*?)\s+([a-z][a-z0-9-]+)\s*$`)

// reduceStylelint parses stylelint's default reporter. Each finding keeps its
// file, line, column, rule and message; identical findings fold into one line
// naming the range and the count. The file headers and the run summary are kept
// as ordinary lines.
//
// A finding is only accepted under a recognized file header. stylelint accepts
// more syntaxes than any extension list names (.pcss, .styl, .astro, .mdx, …),
// so attributing an unheaded finding to a stand-in name would print a file the
// reader never wrote; the shared core clears the file at any unrecognized line
// and the parse then rejects the finding, which is kept verbatim instead.
func reduceStylelint(raw []byte) Result {
	return reduceGroupedByFile(raw, groupSpec{
		header: stylelintHeader,
		parse: func(line, file string) (diag, bool) {
			if file == "" {
				return diag{}, false
			}
			m := stylelintIssue.FindStringSubmatch(line)
			if m == nil {
				return diag{}, false
			}
			row, _ := strconv.Atoi(m[1])
			col, _ := strconv.Atoi(m[2])
			return diag{file: file, line: row, col: col, sev: "error", code: m[4], msg: strings.TrimSpace(m[3])}, true
		},
	})
}
