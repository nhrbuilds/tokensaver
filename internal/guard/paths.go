package guard

import "bytes"

const PathsHeader = "[paths grouped by directory]\n"

// SamePaths consumes each original record in order. A standalone path is
// literal. For a group the first field includes the trailing slash and
// each subsequent field is a separate basename, including duplicates.
func SamePaths(raw, view []byte) bool {
	body, ok := bytes.CutPrefix(view, []byte(PathsHeader))
	if !ok || len(raw) == 0 {
		return false
	}
	for len(body) > 0 {
		var row []byte
		row, body, _ = bytes.Cut(body, []byte{'\n'})
		dir, names, group := bytes.Cut(row, []byte{' '})
		if !group {
			if len(row) == 0 {
				return false
			}
			path, rest, ended := bytes.Cut(raw, []byte{'\n'})
			if !ended || !bytes.Equal(path, row) {
				return false
			}
			raw = rest
			continue
		}
		if !bytes.HasSuffix(dir, []byte{'/'}) || !bytes.Contains(names, []byte{' '}) {
			return false
		}
		for name := range bytes.SplitSeq(names, []byte{' '}) {
			path, rest, ended := bytes.Cut(raw, []byte{'\n'})
			base, prefixed := bytes.CutPrefix(path, dir)
			if !ended || !prefixed || len(name) == 0 || bytes.IndexByte(name, '/') >= 0 || !bytes.Equal(base, name) {
				return false
			}
			raw = rest
		}
	}
	return len(raw) == 0
}
