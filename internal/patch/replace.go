package patch

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ReplacementPlan binds an explicitly uniform edit to the original targets.
// Coordinates always refer to source bytes, never text inserted by another rule.
type ReplacementPlan struct {
	base    string
	files   []File
	matches []string
	hits    [][]hit
	counts  [][]int
}

type hit struct{ pos, rule int }

func wordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Pc, r)
}

func PlanReplacements(files, context []File, matches []string, word bool) (*ReplacementPlan, error) {
	if err := ValidateMatches(matches); err != nil {
		return nil, err
	}
	for _, m := range matches {
		if !ValidText(m) {
			return nil, errors.New("invalid control character in replacement selector")
		}
	}
	mode := "replace"
	if word {
		mode = "replace-word"
	}
	p := &ReplacementPlan{files: slices.Clone(files), matches: slices.Clone(matches), base: coordinateBase(mode, files, context, matches)}
	total := 0
	found := make([]bool, len(matches))
	for _, f := range files {
		if err := ValidateTarget(f); err != nil {
			return nil, err
		}
		var hits []hit
		counts := make([]int, len(matches))
		for i, m := range matches {
			for start := 0; start < len(f.Text); {
				offset := strings.Index(f.Text[start:], m)
				if offset < 0 {
					break
				}
				pos := start + offset
				// Advance one byte so even self-overlapping literals are detected.
				start = pos + 1
				if word {
					left, _ := utf8.DecodeLastRuneInString(f.Text[:pos])
					right, _ := utf8.DecodeRuneInString(f.Text[pos+len(m):])
					if wordChar(left) || wordChar(right) {
						continue
					}
				}
				total++
				if total > 65536 {
					return nil, errors.New("more than 65536 replacements, narrow the targets")
				}
				hits = append(hits, hit{pos, i})
				counts[i]++
				found[i] = true
			}
		}
		if len(hits) == 0 {
			return nil, fmt.Errorf("no replacements in %q, use --context for read-only evidence", f.Path)
		}
		slices.SortFunc(hits, func(a, b hit) int { return a.pos - b.pos })
		end := 0
		for _, h := range hits {
			if h.pos < end {
				return nil, fmt.Errorf("overlapping replacement matches in %q", f.Path)
			}
			end = h.pos + len(matches[h.rule])
		}
		p.hits = append(p.hits, hits)
		p.counts = append(p.counts, counts)
	}
	for i, ok := range found {
		if !ok {
			return nil, fmt.Errorf("--match %d was absent from every target", i+1)
		}
	}
	return p, nil
}

func (p *ReplacementPlan) Base() string { return p.base }

func (p *ReplacementPlan) Summary() string {
	var out strings.Builder
	for i, f := range p.files {
		fmt.Fprintf(&out, "%s %v\n", f.Path, p.counts[i])
	}
	return out.String()
}

// Proposal requires each old value as well as the base. An accidental reorder
// must never silently assign a new value to the wrong selector.
func (p *ReplacementPlan) Proposal(reply []byte) (string, error) {
	pairs, err := parseProposal(reply, p.base)
	if err != nil {
		return "", err
	}
	if len(pairs) != len(p.matches) {
		return "", errors.New("expected one pair per --match")
	}
	values := make([]string, len(pairs))
	for i, raw := range pairs {
		pair, ok := parseLines(raw)
		if !ok || len(pair) != 2 || pair[0] != p.matches[i] {
			return "", fmt.Errorf("pair %d must be [original,replacement] in --match order", i+1)
		}
		values[i] = pair[1]
	}
	return p.Diff(values)
}

func (p *ReplacementPlan) Diff(values []string, expected ...int) (string, error) {
	if len(expected) > 0 && len(expected) != len(p.matches) {
		return "", errors.New("supply one --expect per --match or omit all counts")
	}
	for i, want := range expected {
		got := 0
		for _, counts := range p.counts {
			got += counts[i]
		}
		if got != want {
			return "", fmt.Errorf("--match %d: expected %d occurrences, found %d", i+1, want, got)
		}
	}
	if len(values) != len(p.matches) {
		return "", errors.New("supply one --with per --match")
	}
	for i, v := range values {
		if len(v) > 1024 || !ValidText(v) || strings.ContainsAny(v, "\r\n") || strings.TrimSpace(v) == "" || v == p.matches[i] {
			return "", fmt.Errorf("replacement %d must be a different nonblank single line within 1024 bytes", i+1)
		}
	}
	byFile := make([][]change, len(p.files))
	// Bound model-controlled expansion before constructing replacement lines.
	remaining := 4 << 20
	for i, f := range p.files {
		eol := lineEnding(f.Text)
		hits := p.hits[i]
		start, n := 0, 0
		for line := range strings.SplitSeq(strings.TrimSuffix(f.Text, eol), eol) {
			if len(hits) == 0 {
				break
			}
			end := start + len(line)
			if hits[0].pos < end {
				var b strings.Builder
				cursor := start
				for len(hits) > 0 && hits[0].pos < end {
					h := hits[0]
					remaining -= h.pos - cursor + len(values[h.rule])
					if remaining < 0 {
						return "", errors.New("replacement lines exceed 4 MiB")
					}
					b.WriteString(f.Text[cursor:h.pos])
					b.WriteString(values[h.rule])
					cursor = h.pos + len(p.matches[h.rule])
					hits = hits[1:]
				}
				remaining -= end - cursor
				if remaining < 0 {
					return "", errors.New("replacement lines exceed 4 MiB")
				}
				b.WriteString(f.Text[cursor:end])
				if b.String() == line {
					return "", fmt.Errorf("replacements cancel out at %s:%d", f.Path, n+1)
				}
				byFile[i] = append(byFile[i], change{n, n + 1, []string{b.String()}})
			}
			start = end + len(eol)
			n++
		}
	}
	return renderChanges(p.files, byFile, nil)
}
