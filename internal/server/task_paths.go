package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tokensaver/internal/inspect"
	"tokensaver/internal/lazyre"
)

var anchorPart = lazyre.New(`^[\pL\pN_-]{1,256}$`)

func validAnchor(fragment string) bool {
	// Six heading levels are possible. A slash here always separates
	// heading keys and is never passed to the filesystem.
	if strings.Count(fragment, "/") >= 6 {
		return false
	}
	for part := range strings.SplitSeq(fragment, "/") {
		if !anchorPart.MatchString(part) {
			return false
		}
	}
	return true
}

func markdownPath(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".md") || strings.EqualFold(ext, ".markdown")
}

func taskWord(token string) string {
	const marks = "\x60\"'()[]{}<>,;:!?"
	return strings.Trim(strings.TrimRight(strings.Trim(token, marks), "."), marks)
}

// Match an explicit numeric sequence in the basename, never a glob or a
// directory number. Intermediates go through the same checks as the endpoints.
var numberedFile = lazyre.New("^([^/]*?)([0-9]+)(\\.[A-Za-z][A-Za-z0-9.]*)$")

func taskTokens(task string) ([]string, error) {
	fields := strings.Fields(task)
	var tokens []string
	for i, token := range fields {
		if i == 0 || i+1 == len(fields) || !strings.EqualFold(token, "through") {
			tokens = append(tokens, token)
			continue
		}
		left, right := taskWord(fields[i-1]), taskWord(fields[i+1])
		if !(inspect.SourcePath(left) || autoText(left)) || !(inspect.SourcePath(right) || autoText(right)) {
			tokens = append(tokens, token)
			continue
		}
		dir, a := filepath.Split(left)
		other, b := filepath.Split(right)
		x, y := numberedFile.FindStringSubmatch(a), numberedFile.FindStringSubmatch(b)
		if dir != other || x == nil || y == nil || x[1] != y[1] || x[3] != y[3] {
			return nil, errors.New("ambiguous file range, name each file or use matching numbered filenames")
		}
		first, err1 := strconv.ParseUint(x[2], 10, 32)
		last, err2 := strconv.ParseUint(y[2], 10, 32)
		if err1 != nil || err2 != nil || last < first || last-first >= maxBatch {
			return nil, fmt.Errorf("expected an ascending range of at most %d files", maxBatch)
		}
		width := 0
		if len(x[2]) > 1 && x[2][0] == '0' {
			width = len(x[2])
		}
		if width > 10 || fmt.Sprintf("%0*d", width, last) != y[2] {
			return nil, errors.New("inconsistent filename range padding")
		}
		// Endpoints are handled by the surrounding loop.
		for n := first + 1; n < last; n++ {
			tokens = append(tokens, fmt.Sprintf("%s%s%0*d%s", dir, x[1], width, n, x[3]))
		}
	}
	return tokens, nil
}

func visibleFile(root *os.Root, path string) error {
	if !filepath.IsLocal(path) || strings.ContainsAny(path, ":\\") {
		return fmt.Errorf("expected a project-relative path: %q", path)
	}
	parts := strings.Split(path, "/")
	if len(parts) > 64 {
		return errors.New("project path too deep")
	}
	for i, part := range parts {
		if part == "" || strings.HasPrefix(part, ".") {
			return fmt.Errorf("auto requires a visible relative path: %q", path)
		}
		info, err := root.Lstat(filepath.FromSlash(strings.Join(parts[:i+1], "/")))
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || i == len(parts)-1 && !info.Mode().IsRegular() {
			return fmt.Errorf("auto requires regular files without symlinks: %q", path)
		}
	}
	return nil
}

// namedFields limits supplemental JSON selectors to list items, quoted
// names and explicitly labelled keys. Ordinary prose (e.g. "in" or "is")
// must not cause arbitrary matching root values to be returned.
func namedFields(tokens []string) []string {
	join := func(word string) bool {
		switch strings.ToLower(taskWord(word)) {
		case "and", "or", "vs", "plus":
			return true
		}
		return false
	}
	var words []string
	for i, token := range tokens {
		word := taskWord(token)
		if word == "" || autoText(word) || join(word) {
			continue
		}
		listed := strings.HasSuffix(token, ",") || i+1 < len(tokens) && join(tokens[i+1])
		if i > 0 {
			previous := tokens[i-1]
			listed = listed || strings.HasSuffix(previous, ",") || join(previous)
			switch strings.ToLower(taskWord(previous)) {
			case "key", "field", "top-level":
				listed = true
			}
		}
		if listed || strings.HasPrefix(token, "\x60") || strings.HasPrefix(token, "\"") {
			words = append(words, word)
		}
	}
	return words
}
