package patch

import (
	"fmt"
	"strings"
)

// ValidateCreations keeps file names entirely under caller control. Reject
// collisions even on case-insensitive filesystems, including file/dir pairs.
func ValidateCreations(files, context []File, create []string) error {
	if len(create) == 0 {
		return nil
	}
	paths := make([]string, 0, len(files)+len(context)+len(create))
	for _, group := range [][]File{files, context} {
		for _, f := range group {
			paths = append(paths, strings.ToLower(f.Path))
		}
	}
	for _, name := range create {
		if !ValidPath(name) || strings.HasSuffix(name, ".") || strings.Contains(name, "./") {
			return fmt.Errorf("invalid new file path %q", name)
		}
		key := strings.ToLower(name)
		for _, other := range paths {
			if key == other || strings.HasPrefix(other, key+"/") || strings.HasPrefix(key, other+"/") {
				return fmt.Errorf("conflicting new file path %q", name)
			}
		}
		paths = append(paths, key)
	}
	return nil
}

// Use the same unified format as existing targets. New files have an empty
// original range and LF-terminated lines, with no model-controlled metadata.
func renderCreations(existing string, paths []string, additions [][]string) (string, error) {
	if len(paths) == 0 {
		return existing, nil
	}
	var out strings.Builder
	out.WriteString(existing)
	for i, name := range paths {
		lines := additions[i]
		if len(lines) == 0 {
			return "", fmt.Errorf("missing content for new file %q", name)
		}
		fmt.Fprintf(&out, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", name, len(lines))
		for _, line := range lines {
			out.WriteByte('+')
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	return out.String(), nil
}
