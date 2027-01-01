package guard

import "strings"

// ExactCommits accepts one flat group only. Compare each block as read,
// including the separator before the next commit and the final newline.
func ExactCommits(raw, view string) bool {
	if len(raw) > 2<<20 || len(view) >= len(raw) || strings.Contains(raw, "⟦") {
		return false
	}
	header, rest, ok := strings.Cut(view, "\n")
	numbered := header == "[same text after each commit, replace "+FileNumber+"]"
	if !ok || !numbered && header != "[same text after each commit]" {
		return false
	}
	names, body, ok := strings.Cut(rest, "\n[shared text]\n")
	if !ok || !strings.HasSuffix(body, "\n") || len(body) > 70000 || strings.Contains(body, FileNumber) != numbered {
		return false
	}
	count := strings.Count(names, "\n") + 1
	if count < 4 || count > 128 {
		return false
	}
	for name := range strings.SplitSeq(names, "\n") {
		n := ""
		if numbered {
			marker, tail, ok := strings.Cut(name, " ")
			if !ok || !strings.HasPrefix(marker, "N=") {
				return false
			}
			n, name = marker[2:], tail
			if n == "" || len(n) > 9 || strings.Trim(n, "0123456789") != "" {
				return false
			}
		}
		if !strings.HasPrefix(name, "commit ") {
			return false
		}
		raw, ok = strings.CutPrefix(raw, name+"\n")
		if !ok {
			return false
		}
		raw, ok = strings.CutPrefix(raw, strings.ReplaceAll(body, FileNumber, n))
		if !ok {
			return false
		}
		count--
		if count > 0 {
			raw, ok = strings.CutPrefix(raw, "\n")
			if !ok {
				return false
			}
		}
	}
	return raw == ""
}
