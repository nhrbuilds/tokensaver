package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/lazyre"
)

// DiffPath identifies supported saved patch extensions.
func DiffPath(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".diff") || strings.EqualFold(ext, ".patch")
}

// DiffFiles matches repository-relative names on either side of a change.
// Names are data in the patch. Never resolve them on the local filesystem.
func DiffFiles(ctx context.Context, data []byte, paths []string) ([]SourceRange, error) {
	if err := validateScopeNames(paths); err != nil {
		return nil, err
	}
	return diffRanges(ctx, data, paths, nil)
}

// A block includes all metadata, all hunks and the original terminators.
// Validate the entire stream before releasing any span. In particular, +/-
// lines that look like old/new headers inside a hunk cannot select a path.
func diffRanges(ctx context.Context, data []byte, paths, literals []string) ([]SourceRange, error) {
	if len(data) == 0 || len(data) > 2<<20 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("expected a UTF-8 Git patch up to 2 MiB")
	}
	text := string(data)
	var out []SourceRange
	found := make([]bool, len(paths))
	pos, row := 0, 1
	for pos < len(text) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := len(text)
		if n := strings.Index(text[pos:], "\ndiff --git "); n >= 0 {
			end = pos + n + 1
		}
		block := text[pos:end]
		old, newPath, lines, ok := diffBlock(ctx, block)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("unsupported or incomplete Git patch at line %d", row)
		}
		keep := slices.ContainsFunc(literals, func(term string) bool { return strings.Contains(block, term) })
		for i, p := range paths {
			if p == old || p == newPath {
				found[i] = true
				keep = true
			}
		}
		if keep {
			out = append(out, SourceRange{Start: pos, End: end, First: row, Last: row + lines - 1})
		}
		pos, row = end, row+lines
	}
	if i := slices.Index(found, false); i >= 0 {
		return nil, fmt.Errorf("path %q not found in Git patch", paths[i])
	}
	return out, ctx.Err()
}

var hunkHeader = lazyre.New(`^@@ -[0-9]+(?:,([0-9]+))? \+[0-9]+(?:,([0-9]+))? @@(?: |$)`)

func hunkSize(s string) int {
	if s == "" {
		return 1
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n > 2<<20 {
		return -1
	}
	return int(n)
}

// Accept standard a/ and b/ Git patches, including pure rename, mode,
// binary marker and empty-file changes. Refuse combined diffs, inline
// binary payloads, custom prefixes and inconsistent hunk lengths.
func diffBlock(ctx context.Context, block string) (old, newPath string, n int, ok bool) {
	first, rest, _ := strings.Cut(block, "\n")
	pair, valid := strings.CutPrefix(strings.TrimSuffix(first, "\r"), "diff --git ")
	if !valid {
		return
	}
	old, newPath = diffPaths(pair)
	if old == "" || newPath == "" {
		return
	}
	n = 1
	var before, after int
	meta := changeMeta{old: old, next: newPath}
	var minus, plus, hunks, canMark bool
	for raw := range strings.SplitAfterSeq(rest, "\n") {
		if raw == "" {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		n++
		line := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
		switch {
		case line == `\ No newline at end of file` && canMark:
			canMark = false
		case before > 0 || after > 0:
			if len(line) == 0 {
				return
			}
			switch line[0] {
			case ' ':
				before--
				after--
			case '+':
				after--
			case '-':
				before--
			default:
				return
			}
			if before < 0 || after < 0 {
				return
			}
			canMark = true
		case strings.HasPrefix(line, "@@ "):
			m := hunkHeader.FindStringSubmatch(line)
			if !plus || m == nil {
				return
			}
			before, after = hunkSize(m[1]), hunkSize(m[2])
			if before < 0 || after < 0 || before+after == 0 {
				return
			}
			hunks, canMark = true, false
		case hunks || meta.binary || plus:
			return
		case minus:
			name, has := strings.CutPrefix(line, "+++ ")
			plus = has && fileLabel(name, "b/"+newPath, meta.remove)
			if !plus {
				return
			}
		case strings.HasPrefix(line, "--- "):
			minus = fileLabel(line[4:], "a/"+old, meta.create)
			if !minus {
				return
			}
		case !meta.accept(line):
			return
		}
	}
	ok = before == 0 && after == 0 && minus == hunks && meta.complete(hunks)
	return
}

// Metadata is separate from +/- hunk text. Bind both rename/copy labels
// and the file pair to the names on the diff --git line.
type changeMeta struct {
	old, next                                           string
	move                                                string
	moved, oldMode, mode, create, remove, index, binary bool
}

func (m *changeMeta) accept(s string) bool {
	switch {
	case strings.HasPrefix(s, "rename from "), strings.HasPrefix(s, "copy from "):
		if m.move != "" {
			return false
		}
		kind, source, _ := strings.Cut(s, " from ")
		m.move = kind
		return gitName(source) == m.old
	case strings.HasPrefix(s, "rename to "), strings.HasPrefix(s, "copy to "):
		kind, target, _ := strings.Cut(s, " to ")
		if m.moved || kind != m.move || gitName(target) != m.next {
			return false
		}
		m.moved = true
	case strings.HasPrefix(s, "Binary files ") && strings.HasSuffix(s, " differ"):
		m.binary = true
	case strings.HasPrefix(s, "new file mode "):
		m.create = true
	case strings.HasPrefix(s, "deleted file mode "):
		m.remove = true
	case strings.HasPrefix(s, "old mode "):
		m.oldMode = true
	case strings.HasPrefix(s, "new mode "):
		m.mode = true
	case strings.HasPrefix(s, "index "):
		m.index = true
	case strings.HasPrefix(s, "similarity index "), strings.HasPrefix(s, "dissimilarity index "):
	default:
		return false
	}
	return true
}

func (m changeMeta) complete(body bool) bool {
	if (m.move != "") != m.moved || (m.old != m.next && !m.moved) || m.mode != m.oldMode || m.create && m.remove {
		return false
	}
	return body || m.mode || m.moved || m.binary || (m.create || m.remove) && m.index
}

func fileLabel(s, want string, absent bool) bool {
	s = strings.TrimSuffix(s, "\t")
	if absent {
		return s == "/dev/null"
	}
	return gitName(s) == want
}

func gitName(s string) string {
	if strings.HasPrefix(s, `"`) {
		decoded, err := strconv.Unquote(s)
		if err != nil || !utf8.ValidString(decoded) {
			return ""
		}
		return decoded
	}
	return s
}

// Git may leave spaces unquoted. Reject ambiguous separators instead
// of silently assigning a change to a different path.
func diffPaths(pair string) (string, string) {
	cut := -1
	for i := range len(pair) {
		if pair[i] == ' ' && (strings.HasPrefix(pair[i+1:], "b/") || strings.HasPrefix(pair[i+1:], `"b/`)) {
			if cut >= 0 {
				return "", ""
			}
			cut = i
		}
	}
	if cut < 0 {
		return "", ""
	}
	a, okA := strings.CutPrefix(gitName(pair[:cut]), "a/")
	b, okB := strings.CutPrefix(gitName(pair[cut+1:]), "b/")
	if !okA || !okB {
		return "", ""
	}
	return a, b
}

// DiffHunks filters one validated file block, retaining the metadata at
// the beginning and joining adjacent hunks without duplicating any lines.
func DiffHunks(ctx context.Context, data []byte, file SourceRange, match string) ([]SourceRange, int, int, error) {
	if err := validateScopeNames([]string{match}); err != nil {
		return nil, 0, 0, err
	}
	if file.Start < 0 || file.End > len(data) || file.Start >= file.End {
		return nil, 0, 0, errors.New("invalid patch range")
	}
	var spans []SourceRange
	kept, total := 0, 0
	pos, row := file.Start, file.First
	for pos < file.End {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		end := file.End
		if j := bytes.Index(data[pos:end], []byte("\n@@ ")); j >= 0 {
			end = pos + j + 1
		}
		text := data[pos:end]
		last := row + bytes.Count(text, []byte("\n")) - 1
		if text[len(text)-1] != '\n' {
			last++
		}
		if pos == file.Start {
			spans = append(spans, SourceRange{Start: pos, End: end, First: row, Last: last})
		} else {
			total++
			if bytes.Contains(text, []byte(match)) {
				kept++
				prev := &spans[len(spans)-1]
				if prev.End == pos {
					prev.End, prev.Last = end, last
				} else {
					spans = append(spans, SourceRange{Start: pos, End: end, First: row, Last: last})
				}
			}
		}
		pos, row = end, last+1
	}
	if kept == 0 {
		return nil, 0, total, fmt.Errorf("no matching hunks in change starting at line %d", file.First)
	}
	return spans, kept, total, nil
}
