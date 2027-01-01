package analyze

import (
	"strings"
	"unicode/utf8"

	"tokensaver/internal/guard"
)

// Never infer line numbers from a matching line that happens to start
// with digits. Only accept -n and ordinary short flag clusters containing it.
func numberedGrep(argv []string) bool {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch a {
		case "--":
			return false
		case "--line-number":
			return true
		case "-g", "--glob", "--iglob", "-t", "-T", "--type", "--type-not", "-m", "--max-count", "--sort", "--sortr", "--color", "--include", "--exclude", "--exclude-dir", "--exclude-from":
			i++ // This option's value may itself resemble a flag.
			continue
		}
		if len(a) < 2 || a[0] != '-' || a[1] == '-' || !strings.Contains(a, "n") {
			continue
		}
		if strings.Trim(a[1:], "nriHvRwFxEsISUu") == "" {
			return true
		}
	}
	return false
}

// compactSearch keeps each matched line verbatim and in order. Only adjacent
// identical matches in the same file can share a row. Diagnostic rows always
// get their own line. A second parser must reconstruct the original stream.
func compactSearch(raw []byte, isFile func(string) bool) Result {
	if len(raw) == 0 || !utf8.Valid(raw) || raw[len(raw)-1] != '\n' {
		return Result{}
	}
	source := string(raw)
	if strings.ContainsAny(source, "\x00\x1b\r") {
		return Result{}
	}
	var b strings.Builder
	b.WriteString(guard.SearchHeader)
	known := make(map[string]bool)
	var current, previous string
	shared := 0
	for line := range strings.SplitSeq(source[:len(source)-1], "\n") {
		file, tail, ok := strings.Cut(line, ":")
		if !ok || !looksLikePath(file) || strings.TrimSpace(file) != file {
			return Result{}
		}
		number, body, ok := strings.Cut(tail, ":")
		if !ok || !allDigits(number) || number[0] == '0' || grepAmbiguousTail.MatchString(body) {
			return Result{}
		}
		if file != current && !known[file] {
			if !isFile(file) {
				return Result{}
			}
			known[file] = true
		}
		if file == current && body == previous && shared < 64 && !sensitiveLog.MatchString(line) && !guard.HasDiagnostic([]byte(line)) {
			b.WriteByte(',')
			b.WriteString(number)
			shared++
			continue
		}
		if current != "" {
			b.WriteByte(':')
			b.WriteString(previous)
			b.WriteByte('\n')
		}
		if current != file {
			b.WriteString(file)
			b.WriteByte('\n')
			current = file
		}
		b.WriteString(number)
		previous = body
		shared = 1
	}
	b.WriteByte(':')
	b.WriteString(previous)
	view := b.String()
	// Reserve space for the mandatory recall hint as well as its ID.
	if len(view)+80 >= len(raw) || estimate(view)+40 >= estimate(source) {
		return Result{Text: source}
	}
	if !guard.SameSearch(raw, []byte(view)) {
		return Result{}
	}
	return Result{Text: view, Cut: true}
}
