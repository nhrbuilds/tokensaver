package guard

import "bytes"

// SearchHeader identifies numbered results. A path line has no colon.
// Each subsequent row lists the original line numbers for one literal match.
const SearchHeader = "[matches by file, line numbers before colon]\n"

// SameSearch checks a compact view against *every* byte of numbered search
// output in order, without expanding it into a second buffer. The command
// runner terminates the view with LF while MCP checks it before termination.
func SameSearch(raw, view []byte) bool {
	view, ok := bytes.CutPrefix(view, []byte(SearchHeader))
	if !ok || len(raw) == 0 {
		return false
	}
	var file []byte
	haveMatch := false
	for len(view) > 0 {
		line, rest, _ := bytes.Cut(view, []byte("\n"))
		view = rest
		numbers, content, row := bytes.Cut(line, []byte(":"))
		if !row {
			if len(line) == 0 || len(file) > 0 && !haveMatch {
				return false
			}
			file, haveMatch = line, false
			continue
		}
		if len(file) == 0 {
			return false
		}
		for num := range bytes.SplitSeq(numbers, []byte(",")) {
			if len(num) == 0 || num[0] == '0' {
				return false
			}
			for _, c := range num {
				if c < '0' || c > '9' {
					return false
				}
			}
			for _, part := range [][]byte{file, {':'}, num, {':'}, content, {'\n'}} {
				raw, ok = bytes.CutPrefix(raw, part)
				if !ok {
					return false
				}
			}
			haveMatch = true
		}
	}
	return haveMatch && len(raw) == 0
}
