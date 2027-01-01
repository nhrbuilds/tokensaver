package patch

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// LineBase binds a single-line proposal to the files and ordered filters.
func LineBase(files, context []File, matches []string) string {
	return coordinateBase("lines", files, context, matches)
}

// RelativeBase separates indentation-relative replacements from absolute lines.
func RelativeBase(files, context []File, matches []string) string {
	return coordinateBase("relative", files, context, matches)
}

// NumberedBase binds inclusive line ranges to the ordered targets and context.
// A different editing mode must not reuse the same snapshot identifier.
func NumberedBase(files, context []File) string {
	return coordinateBase("numbered", files, context, nil)
}

// Lengths keep the field boundaries independent of their contents.
func coordinateBase(mode string, files, context []File, matches []string) string {
	h := sha256.New()
	fmt.Fprintf(h, "tokensaver:%s:v1:%d:", mode, len(matches))
	for _, literal := range matches {
		fmt.Fprintf(h, "%d:%s", len(literal), literal)
	}
	for _, group := range [][]File{files, context} {
		fmt.Fprintf(h, "%d:", len(group))
		for _, f := range group {
			fmt.Fprintf(h, "%d:%s%d:%s", len(f.Path), f.Path, len(f.Text), f.Text)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:10])
}

// ValidateMatches checks the literal filters without changing their spelling
// or trimming whitespace that might be part of the requested match.
func ValidateMatches(matches []string) error {
	if len(matches) < 1 || len(matches) > 8 {
		return errors.New("select 1–8 distinct line matches")
	}
	for i, literal := range matches {
		if len(literal) > 256 || !utf8.ValidString(literal) || strings.TrimSpace(literal) == "" || strings.ContainsAny(literal, "\r\n") {
			return fmt.Errorf("match %d: expected a nonblank single-line UTF-8 literal up to 256 bytes", i+1)
		}
		if slices.Contains(matches[:i], literal) {
			return fmt.Errorf("match %d: duplicate literal", i+1)
		}
	}
	return nil
}

// MatchesLine applies the same case-sensitive literal selection when preparing
// the prompt and when validating the model's choice against the original.
func MatchesLine(line string, matches []string) bool {
	return slices.ContainsFunc(matches, func(literal string) bool {
		return literal != "" && strings.Contains(line, literal)
	})
}

// LineDiff accepts [base, [target number, original line number, new lines], ...].
// Both coordinates are one-based and always refer to the original snapshot.
func LineDiff(files, context []File, matches []string, response []byte) (string, error) {
	if err := ValidateMatches(matches); err != nil {
		return "", err
	}
	edits, err := parseProposal(response, LineBase(files, context, matches))
	if err != nil {
		return "", err
	}
	return coordinateDiff(files, edits, matches, false, nil)
}

// NumberedDiff accepts [base, [target, first, last, new lines], ...].
// The inclusive one-based line ranges describe the original target, even
// when another edit changes its length. An empty replacement deletes the range.
func NumberedDiff(files, context []File, response []byte) (string, error) {
	edits, err := parseProposal(response, NumberedBase(files, context))
	if err != nil {
		return "", err
	}
	return coordinateDiff(files, edits, nil, false, nil)
}

// Only the filtered single-line format supplies matches. The other format
// supplies both endpoints and may be restricted to selected functions.
func coordinateDiff(files []File, edits []json.RawMessage, matches []string, relative bool, scope *Scope) (string, error) {
	remaining := MaxResponse
	seen := make(map[string]bool)
	for i, file := range files {
		if err := ValidateTarget(file); err != nil {
			return "", fmt.Errorf("file %d: %w", i+1, err)
		}
		if seen[file.Path] {
			return "", fmt.Errorf("duplicate target %q", file.Path)
		}
		seen[file.Path] = true
	}
	original := make([][]string, len(files))
	byFile := make([][]change, len(files))
	width := 4
	format := "[target number, first line, last line, new lines]"
	if matches != nil {
		width = 3
		format = "[target number, original line number, new lines]"
	}
	for i, item := range edits {
		var fields []json.RawMessage
		var target, first, last int
		if json.Unmarshal(item, &fields) != nil || len(fields) != width ||
			json.Unmarshal(fields[0], &target) != nil || target < 1 || target > len(files) ||
			json.Unmarshal(fields[1], &first) != nil || first < 1 {
			return "", fmt.Errorf("edit %d: expected %s", i+1, format)
		}
		if matches != nil {
			last = first
		} else if json.Unmarshal(fields[2], &last) != nil || last < first {
			return "", fmt.Errorf("edit %d: expected an inclusive original range starting at line %d", i+1, first)
		}
		next, ok := parseLines(fields[width-1])
		if !ok {
			return "", fmt.Errorf("edit %d: expected an array of UTF-8 lines without line endings", i+1)
		}
		index := target - 1
		if original[index] == nil {
			text := files[index].Text
			eol := lineEnding(text)
			original[index] = strings.Split(strings.TrimSuffix(text, eol), eol)
		}
		lines := original[index]
		if matches != nil && (first > len(lines) || !MatchesLine(lines[first-1], matches)) {
			return "", fmt.Errorf("edit %d: select an original matching line in %q", i+1, files[index].Path)
		}
		if last > len(lines) {
			return "", fmt.Errorf("edit %d: original line %d exceeds %d lines in %q", i+1, last, len(lines), files[index].Path)
		}
		if scope != nil && !scope.permits(index, first, last) {
			return "", fmt.Errorf("edit %d: original lines must stay inside one selected function in %q", i+1, files[index].Path)
		}
		if relative {
			if err := indentReplacement(lines[first-1], next, &remaining); err != nil {
				return "", fmt.Errorf("edit %d: %w", i+1, err)
			}
		}
		if slices.Equal(lines[first-1:last], next) {
			return "", fmt.Errorf("edit %d: replacement must change the line", i+1)
		}
		byFile[index] = append(byFile[index], change{first - 1, last, next})
	}
	return renderChanges(files, byFile, original)
}

// A deletion and an adjacent expansion can cancel each other, even though
// each individual replacement differs from its original line.
func unchangedLines(lines []string, changes []change) bool {
	before, after := 0, 0
	for _, c := range changes {
		// Compare the untouched gap and replacement against their resulting
		// positions without allocating a second copy of the file.
		gap := lines[before:c.start]
		if after+len(gap)+len(c.replacement) > len(lines) || !slices.Equal(gap, lines[after:after+len(gap)]) {
			return false
		}
		after += len(gap)
		if !slices.Equal(c.replacement, lines[after:after+len(c.replacement)]) {
			return false
		}
		after += len(c.replacement)
		before = c.end
	}
	return before == after
}

// The caller explicitly chose relative indentation. Preserve tabs exactly,
// leave blank lines empty, and never infer an indentation level from the reply.
func indentReplacement(original string, replacement []string, remaining *int) error {
	prefix := original[:len(original)-len(strings.TrimLeft(original, " \t"))]
	first := true
	for i, line := range replacement {
		if line == "" {
			continue
		}
		if first && (line[0] == ' ' || line[0] == '\t') {
			return errors.New("first nonempty relative line must start at column one")
		}
		first = false
		*remaining -= len(prefix) + len(line)
		if *remaining < 0 {
			return errors.New("indented replacements exceed 256 KiB")
		}
		replacement[i] = prefix + line
	}
	return nil
}
