package inspect

import (
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"

	"tokensaver/internal/recall"
)

// Prefix blocks are a wire encoding only. Cache revisions, tags and edit
// positions always refer to the original lines, including line endings.
// A block consists of "@N prefix\n" followed by N literal suffix lines.
// Refuse any original marker collision rather than escaping user data.
func prefixBlocks(text string) (string, bool) {
	if len(text) < 192 || strings.HasPrefix(text, "@") || strings.Contains(text, "\n@") {
		return text, false
	}
	rows := split(text)
	var b strings.Builder
	for i := 0; i < len(rows); {
		prefix := ""
		if i+2 < len(rows) {
			a, z := rows[i], rows[i+2]
			n := 0
			for n < min(len(a), len(z), 512) && a[n] == z[n] && a[n] != '\n' && a[n] != '\r' {
				n++
			}
			// Split only at visible boundaries, never in a UTF-8 character.
			if k := strings.IndexByte(a[:n], ':'); k >= 9 {
				prefix = a[:k+1]
			} else if k := strings.LastIndexAny(a[:n], "/: \t="); k >= 9 {
				prefix = a[:k+1]
			}
		}
		j := i
		if prefix != "" {
			for j < len(rows) && len(rows[j]) > len(prefix) && strings.HasPrefix(rows[j], prefix) {
				j++
			}
		}
		if j-i < 3 {
			b.WriteString(rows[i])
			i++
			continue
		}
		b.WriteByte('@')
		b.WriteString(strconv.Itoa(j - i))
		b.WriteByte(' ')
		b.WriteString(prefix)
		b.WriteByte('\n')
		for _, row := range rows[i:j] {
			b.WriteString(row[len(prefix):])
		}
		i = j
	}
	if b.Len()*10 >= len(text)*9 || !matchesBlocks(b.String(), text) {
		return text, false
	}
	return b.String(), true
}

// Replay against the exact bytes before sending a block. Never build an
// unbounded decoded string from a count supplied by a command.
func matchesBlocks(encoded, original string) bool {
	prefix, left := "", 0
	for row := range strings.SplitAfterSeq(encoded, "\n") {
		if row == "" {
			break
		}
		if left == 0 && row[0] == '@' {
			num, value, ok := strings.Cut(strings.TrimSuffix(row[1:], "\n"), " ")
			count, err := strconv.Atoi(num)
			if !ok || err != nil || count < 3 || value == "" || !strings.HasSuffix(row, "\n") {
				return false
			}
			left, prefix = count, value
			continue
		}
		if left > 0 {
			var ok bool
			original, ok = strings.CutPrefix(original, prefix)
			if !ok {
				return false
			}
			left--
		}
		var ok bool
		original, ok = strings.CutPrefix(original, row)
		if !ok {
			return false
		}
	}
	return original == "" && left == 0
}

// rawIndex uses a fixed zero slot for each omitted row. Neither the
// revision nor the recorded size depends on its contents.
func rawIndex(text string, lines []string) ([]digest, string, int, error) {
	size := len(text)
	var suffix strings.Builder
	skip, ok := recall.VolatileLines([]byte(text))
	if !ok {
		return nil, "", 0, errors.New("cannot build a reusable line index")
	}
	for i := 0; i < len(skip); {
		j := i
		for j+1 < len(skip) && skip[j+1] == skip[j]+1 {
			j++
		}
		if i == 0 {
			suffix.WriteByte(' ')
		} else {
			suffix.WriteByte(',')
		}
		suffix.WriteString(strconv.Itoa(skip[i]))
		if i != j {
			suffix.WriteByte('-')
			suffix.WriteString(strconv.Itoa(skip[j]))
		}
		i = j + 1
	}
	ids := make([]digest, len(lines))
	for i, line := range lines {
		if len(skip) > 0 && i+1 == skip[0] {
			skip = skip[1:]
			size -= len(line)
			continue
		}
		ids[i] = sha256.Sum256([]byte(line))
		if ids[i] == (digest{}) || ids[i] == (digest{1}) {
			return nil, "", 0, errors.New("reserved line digest")
		}
	}

	return ids, suffix.String(), size, nil
}

// A grouped edit reply uses the same grammar for all inserted strings.
// An unencoded '@' outside a block would look like a control line.
func groupedEdits(edits []Edit) (string, bool) {
	blocks := make([]Edit, len(edits))
	changed := false
	for i, e := range edits {
		body, packed := prefixBlocks(e.Insert)
		if !packed && (strings.HasPrefix(body, "@") || strings.Contains(body, "\n@")) {
			return "", false
		}
		changed = changed || packed
		blocks[i] = Edit{At: e.At, Delete: e.Delete, Insert: body}
	}
	if !changed {
		return "", false
	}
	data, err := encodeEdits(blocks)
	return data, err == nil
}
