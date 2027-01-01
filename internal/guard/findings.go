package guard

import "strings"

const (
	FindingsPrefix = "[same findings for each file"
	FilePath       = "⟦file⟧"
	FileNumber     = "⟦N⟧"
)

// ExactFindings verifies each file independently in source order, including
// blank separators. The outer value can only supply decimal digits. Only
// the nonrecursive series notation is accepted within a file.
func ExactFindings(raw, view string) bool {
	if len(raw) > 2<<20 || len(view) >= len(raw) || strings.Contains(raw, FindingsPrefix) || strings.Contains(raw, "⟦") {
		return false
	}
	if strings.HasPrefix(view, "\n") {
		if !strings.HasPrefix(raw, "\n") {
			return false
		}
		raw, view = raw[1:], view[1:]
	}
	grouped := false
	for {
		section, tail, more := strings.Cut(view, "\n\n")
		if !strings.HasPrefix(section, FindingsPrefix) {
			var original string
			var sep bool
			original, raw, sep = strings.Cut(raw, "\n\n")
			if sep != more || !ExactSeries(original, section) {
				return false
			}
		} else {
			grouped = true
			header, rest, ok := strings.Cut(section, "\n")
			numbered := header == FindingsPrefix+", replace "+FileNumber+" before expanding ranges]"
			if !ok || !numbered && header != FindingsPrefix+"]" {
				return false
			}
			names, body, ok := strings.Cut(rest, "\n[findings]\n")
			if !ok || len(body) == 0 || len(body) > 65536 || strings.Contains(body, FileNumber) != numbered || strings.Contains(body, FindingsPrefix) {
				return false
			}
			count := strings.Count(names, "\n") + 1
			if count < 3 || count > 128 {
				return false
			}
			for name := range strings.SplitSeq(names, "\n") {
				path := name
				number := ""
				if numbered {
					prefix, p, ok := strings.Cut(name, " ")
					if !ok || !strings.HasPrefix(prefix, "N=") {
						return false
					}
					number, path = prefix[2:], p
					if len(number) == 0 || len(number) > 9 || strings.Trim(number, "0123456789") != "" {
						return false
					}
				}
				if path == "" || len(path) > 2048 {
					return false
				}
				if strings.Contains(body, FilePath) {
					// Only replay one complete compiler report. Compare each
					// file directly instead of constructing expanded output.
					if more || section != view || strings.ContainsAny(path, "⟦⟨") || strings.Contains(path, "[repeat ") || strings.Count(body, FilePath) > 128 {
						return false
					}
					text := strings.ReplaceAll(body, FileNumber, number)
					text = strings.ReplaceAll(text, FilePath, path)
					if !replaySeries(text, noTables, func(s string) bool {
						var ok bool
						raw, ok = strings.CutPrefix(raw, s)
						return ok
					}) {
						return false
					}
					continue
				}
				original, next, sep := strings.Cut(raw, "\n\n")
				count--
				if sep != (count > 0 || more) {
					return false
				}
				original, ok = strings.CutPrefix(original, path+"\n")
				if !ok || len(body) > len(original) {
					return false
				}
				if !ExactSeries(original, strings.ReplaceAll(body, FileNumber, number)) {
					return false
				}
				raw = next
			}
		}
		if !more {
			return grouped && raw == ""
		}
		view = tail
	}
}
