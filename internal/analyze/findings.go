package analyze

import (
	"fmt"
	"strings"

	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// Share an existing, verified stylish report only when the findings
// stay identical. A file number can vary inside a quoted identifier.
// Never substitute positions, severities, rules or suggested values.
var findingName = lazyre.New("'[a-zA-Z_$][a-zA-Z0-9_$]*(?:⟨[0-9]+\\.\\.[0-9]+⟩)?'")

func findingSection(section string) (path, number, template string) {
	path, body, ok := strings.Cut(section, "\n")
	if !ok || len(path) == 0 || len(path) > 2048 || path[0] == ' ' || len(body) > 65536 || !strings.Contains(body, "[repeat ") || !strings.Contains(body, "  error ") && !strings.Contains(body, "  warning ") && !strings.Contains(body, guard.FilePath) {
		return "", "", ""
	}
	// Match the last decimal run in the basename, including leading zeros.
	base := path[strings.LastIndexAny(path, "/\\")+1:]
	end := strings.LastIndexAny(base, "0123456789") + 1
	if end == 0 {
		return path, "", body
	}
	start := end - 1
	for start > 0 && base[start-1] >= '0' && base[start-1] <= '9' {
		start--
	}
	if end-start > 9 {
		return path, "", body
	}
	number = base[start:end]
	template = findingName.ReplaceAllStringFunc(body, func(id string) string {
		// A number that belongs to an inner range is never a file number.
		prefix, _, _ := strings.Cut(id, "⟨")
		for i := 0; i < len(prefix); {
			j := decimalEnd(prefix, i)
			if i == j {
				i++
				continue
			}
			if prefix[i:j] == number {
				return id[:i] + guard.FileNumber + id[j:]
			}
			i = j
		}
		return id
	})
	if template == body {
		number = ""
	}
	return path, number, template
}

// TSC prints the filename on every line. Share only a complete set of
// matching file reports. Any exception leaves the ordinary renderer in use.
func typeScriptSections(raw string) []string {
	var sections []string
	var path string
	var rows []string
	flush := func() {
		compact, _ := compactRuns(rows, 1, true)
		sections = append(sections, path+"\n"+strings.Join(compact, "\n")+"\n")
		rows = rows[:0]
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(raw, "\n"), "\n") {
		if len(line) > 2048 {
			return nil
		}
		m := tscPlain.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		if m[1] != path {
			if path != "" {
				flush()
			}
			if len(sections) >= 128 {
				return nil
			}
			path = m[1]
		}
		rows = append(rows, guard.FilePath+line[len(path):])
	}
	flush()
	return sections
}

func groupFindings(raw, normal, kind string) string {
	if len(raw) > 2<<20 || strings.Contains(raw, guard.FindingsPrefix) || strings.Contains(raw, "⟦") || strings.Contains(raw, "[findings]") {
		return ""
	}
	var sections []string
	switch kind {
	case "eslint":
		if !strings.Contains(raw, "✖ ") || !strings.Contains(normal, "[repeat ") || strings.Count(normal, "\n\n") > 4096 {
			return ""
		}
		normal = strings.TrimSuffix(normal, "\n") + "\n"
		if !guard.ExactSeries(raw, normal) {
			return ""
		}
		sections = strings.Split(strings.TrimPrefix(normal, "\n"), "\n\n")
	case "tsc":
		sections = typeScriptSections(raw)
	default:
		return ""
	}
	changed := false
	out := make([]string, 0, len(sections))
	for i := 0; i < len(sections); {
		path, num, body := findingSection(sections[i])
		if path == "" {
			out = append(out, sections[i])
			i++
			continue
		}
		var paths strings.Builder
		j := i
		for ; j < len(sections) && j-i < 128; j++ {
			if j > i {
				var next string
				path, num, next = findingSection(sections[j])
				if path == "" || next != body {
					break
				}
			}
			if num != "" {
				fmt.Fprintf(&paths, "N=%s ", num)
			}
			paths.WriteString(path)
			paths.WriteByte('\n')
		}
		if j-i >= 3 {
			label := guard.FindingsPrefix
			if strings.Contains(body, guard.FileNumber) {
				label += ", replace " + guard.FileNumber + " before expanding ranges"
			}
			out = append(out, label+"]\n"+paths.String()+"[findings]\n"+body)
			changed = true
		} else {
			out = append(out, sections[i:j]...)
		}
		i = j
	}
	if !changed || kind == "tsc" && len(out) != 1 {
		return ""
	}
	view := strings.Join(out, "\n\n")
	if strings.HasPrefix(raw, "\n") {
		view = "\n" + view
	}
	if len(view) >= len(normal) || !guard.ExactFindings(raw, view) {
		return ""
	}
	return view
}
