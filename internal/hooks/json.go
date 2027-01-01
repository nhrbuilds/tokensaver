package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
)

func getenv(name string) string { return os.Getenv(name) }

func compile(pattern string) (*regexp.Regexp, error) {
	return regexp.Compile(pattern)
}

func mustJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// The document only holds strings and maps; encoding cannot fail.
		return nil
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}
