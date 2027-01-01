// Package patch converts exact line replacements into reviewable unified diffs.
// It has no filesystem access and never executes or applies a proposal.
package patch

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/guard"
)

const MaxResponse = 256 << 10

type File struct {
	Path, Text string
}

// Base detects stale proposals, including changes in read-only context.
// NUL never occurs in a validated path or source.
func Base(files, context []File, create ...string) string {
	h := sha256.New()
	for group, list := range [][]File{files, context} {
		for _, f := range list {
			fmt.Fprintf(h, "%d%s\x00%s\x00", group, f.Path, f.Text)
		}
	}
	for _, path := range create {
		fmt.Fprintf(h, "2%s\x00\x00", path)
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:10])
}

// ValidPath restricts paths to visible components needing no Git quoting.
func ValidPath(path string) bool {
	for _, part := range strings.Split(path, "/") {
		if part == "" || part[0] == '.' {
			return false
		}
	}
	return strings.IndexFunc(path, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@+-./", r))
	}) < 0
}

func ValidText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r < 32 && r != '\t' && r != '\n' && r != '\r' || r == 127
	})
}

// ValidateTarget rejects sources we cannot reliably turn into line edits.
func ValidateTarget(f File) error {
	if !ValidPath(f.Path) || !ValidText(f.Text) || f.Text == "" {
		return errors.New("expected a visible, nonempty UTF-8 target without control characters")
	}
	n := strings.Count(f.Text, "\n")
	if n > 100000 {
		return errors.New("patch target exceeds 100000 newlines")
	}
	if cr := strings.Count(f.Text, "\r"); cr != 0 && (cr != n || cr != strings.Count(f.Text, "\r\n")) {
		return errors.New("expected consistent LF or CRLF line endings")
	}
	return nil
}

type change struct {
	start, end  int // zero based, end exclusive in original
	replacement []string
}

// Diff validates the entire response before returning any patch. Model output
// can select an ordinal, never a path, command, file mode or patch header.
func Diff(files, context []File, response []byte, create ...string) (string, error) {
	if err := ValidateCreations(files, context, create); err != nil {
		return "", err
	}
	edits, err := parseProposal(response, Base(files, context, create...))
	if err != nil {
		return "", err
	}
	byFile := make([][]change, len(files))
	normalized := make([]string, len(files))
	additions := make([][]string, len(create))
	for i, item := range edits {
		var fields []json.RawMessage
		var target int
		if json.Unmarshal(item, &fields) != nil || len(fields) != 3 || json.Unmarshal(fields[0], &target) != nil || target < 1 || target > len(files)+len(create) {
			return "", fmt.Errorf("edit %d: expected [file number, old lines, new lines]", i+1)
		}
		old, ok := parseLines(fields[1])
		next, valid := parseLines(fields[2])
		if target > len(files) {
			slot := target - len(files) - 1
			if !ok || !valid || len(old) != 0 || len(next) == 0 || additions[slot] != nil || strings.TrimSpace(strings.Join(next, "\n")) == "" {
				return "", fmt.Errorf("edit %d: new file requires one empty old array and nonblank content", i+1)
			}
			additions[slot] = next
			continue
		}
		if !ok || !valid || len(old) == 0 || slices.Equal(old, next) {
			return "", fmt.Errorf("edit %d: use exact nonempty old lines and different new lines", i+1)
		}
		f := files[target-1]
		if normalized[target-1] == "" {
			if err := ValidateTarget(f); err != nil {
				return "", fmt.Errorf("file %d: %w", target, err)
			}
			plain := strings.ReplaceAll(f.Text, "\r\n", "\n")
			normalized[target-1] = "\n" + strings.TrimSuffix(plain, "\n") + "\n"
		}
		text := normalized[target-1]
		needle := "\n" + strings.Join(old, "\n") + "\n"
		pos := strings.Index(text, needle)
		if pos < 0 || strings.Contains(text[pos+1:], needle) {
			return "", fmt.Errorf("edit %d: old lines must match exactly once in %q", i+1, f.Path)
		}
		start := strings.Count(text[:pos], "\n")
		byFile[target-1] = append(byFile[target-1], change{start, start + len(old), next})
	}
	existing, err := renderChanges(files, byFile, nil)
	if err != nil {
		return "", err
	}
	return renderCreations(existing, create, additions)
}

func parseProposal(response []byte, expectedBase string) ([]json.RawMessage, error) {
	if len(response) > MaxResponse || !utf8.Valid(response) {
		return nil, errors.New("expected a UTF-8 proposal up to 256 KiB")
	}
	var items []json.RawMessage
	err := json.Unmarshal(response, &items)
	if err == nil && items != nil && len(items) == 0 {
		return nil, errors.New("no changes proposed, review the task and supply missing context")
	}
	if err != nil || len(items) < 2 || len(items) > 65 {
		return nil, errors.New("expected one JSON array with base and 1–64 edits")
	}
	var base string
	if json.Unmarshal(items[0], &base) != nil || base != expectedBase {
		return nil, errors.New("proposal base mismatch, regenerate with the same files and context in order")
	}
	return items[1:], nil
}

func renderChanges(files []File, byFile [][]change, original [][]string) (string, error) {
	var out strings.Builder
	for i, changes := range byFile {
		if len(changes) == 0 {
			continue
		}
		slices.SortFunc(changes, func(a, b change) int { return a.start - b.start })
		for j := 1; j < len(changes); j++ {
			if changes[j].start < changes[j-1].end {
				return "", fmt.Errorf("overlapping edits in %q", files[i].Path)
			}
		}
		var lines []string
		if original != nil {
			lines = original[i]
			if len(changes) > 1 && unchangedLines(lines, changes) {
				return "", fmt.Errorf("edits leave %q unchanged", files[i].Path)
			}
		}
		if err := render(&out, files[i], lines, changes); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func parseLines(raw json.RawMessage) ([]string, bool) {
	var lines []*string
	if json.Unmarshal(raw, &lines) != nil || lines == nil || !guard.ValidJSON(raw) {
		return nil, false
	}
	result := make([]string, len(lines))
	for i, line := range lines {
		if line == nil || !ValidText(*line) || strings.ContainsAny(*line, "\r\n") {
			return nil, false
		}
		result[i] = *line
	}
	return result, true
}

func lineEnding(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func render(out *strings.Builder, f File, lines []string, changes []change) error {
	eol := lineEnding(f.Text)
	if lines == nil {
		lines = strings.Split(strings.TrimSuffix(f.Text, eol), eol)
	}
	terminated := strings.HasSuffix(f.Text, eol)
	write := func(prefix byte, line string, last bool) {
		out.WriteByte(prefix)
		out.WriteString(line)
		if last && !terminated {
			out.WriteString("\n\\ No newline at end of file\n")
		} else {
			out.WriteString(eol)
		}
	}
	count := len(lines)
	for _, c := range changes {
		count += len(c.replacement) - (c.end - c.start)
	}
	tail := changes[len(changes)-1]
	if count == 0 || count == 1 && !terminated && tail.end == len(lines) && slices.Equal(tail.replacement, []string{""}) {
		return fmt.Errorf("refusing to empty %q", f.Path)
	}
	fmt.Fprintf(out, "--- a/%s\n+++ b/%s\n", f.Path, f.Path)
	const context = 3
	offset := 0
	for len(changes) > 0 {
		// Merge touching context windows. Every coordinate refers to the
		// original file, including when an earlier hunk changed line counts.
		n := 1
		for n < len(changes) && changes[n].start-changes[n-1].end <= 2*context {
			n++
		}
		first := max(0, changes[0].start-context)
		last := min(len(lines), changes[n-1].end+context)
		delta := 0
		for _, c := range changes[:n] {
			delta += len(c.replacement) - (c.end - c.start)
		}
		fmt.Fprintf(out, "@@ -%d,%d +%d,%d @@\n", first+1, last-first, first+offset+1, last-first+delta)
		cursor := first
		through := func(end int, prefix byte) {
			for cursor < end {
				write(prefix, lines[cursor], cursor+1 == len(lines))
				cursor++
			}
		}
		for _, c := range changes[:n] {
			through(c.start, ' ')
			through(c.end, '-')
			for i, line := range c.replacement {
				write('+', line, c.end == len(lines) && i+1 == len(c.replacement))
			}
		}
		through(last, ' ')
		offset += delta
		changes = changes[n:]
	}
	return nil
}
