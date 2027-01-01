package analytics

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"tokensaver/internal/cache"
)

// Display labels live outside the event stream. They are never used as
// filesystem paths, project identifiers, or fields in agent-facing reports.
func validLabel(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 1024 && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func rememberLabel(dir, id, path string) {
	name := filepath.Base(path)
	if !validLabel(name) {
		return
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == path {
		return
	}
	labels := cache.Store{Dir: filepath.Join(dir, "labels")}
	file := filepath.Join(labels.Dir, id)
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		return
	}
	if labels.Check(true) != nil {
		return
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(name)
}

// LocalLabels is for the desktop UI only. Missing labels are normal for
// older usage records. Never use unvalidated event IDs as path components.
func LocalLabels(dir string, ids []string) map[string]string {
	out := map[string]string{}
	labels := cache.Store{Dir: filepath.Join(dir, "labels")}
	if (cache.Store{Dir: dir}).Check(false) != nil || labels.Check(false) != nil {
		return out
	}
	for _, id := range ids {
		if len(id) != 16 {
			continue
		}
		if _, err := hex.DecodeString(id); err != nil {
			continue
		}
		file := filepath.Join(labels.Dir, id)
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
			continue
		}
		if data, err := os.ReadFile(file); err == nil && validLabel(string(data)) {
			out[id] = string(data)
		}
	}
	return out
}
