package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"tokensaver/internal/inspect"
)

func manifestFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json", ".yaml", ".yml", ".toml", ".ini":
		return true
	}
	return false
}

func (plan selection) bareManifest(task string) bool {
	if len(plan.files) != 1 || len(strings.Fields(task)) != 1 {
		return false
	}
	path := plan.files[0]
	return manifestFile(path) && len(plan.sections[path]) == 1
}

func manifestPointer(fragment string) (string, error) {
	pointer, err := url.PathUnescape(fragment)
	if err != nil || strings.Contains(fragment, "#") || !strings.HasPrefix(pointer, "/") || !utf8.ValidString(pointer) || strings.ContainsFunc(pointer, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) {
		return "", errors.New("expected a manifest fragment like settings.yaml#/workers/0/port")
	}
	return pointer, nil
}

// Each pointer gets its own labeled view. Never reinterpret fragments as
// paths on disk or combine them with inferred keys from a different file.
func (c Config) manifestEvidence(ctx context.Context, path string, raw []byte, pointers []string, compact bool, add func(string)) error {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".json" || ext == ".ini" {
		var values []string
		var err error
		if ext == ".ini" {
			values, err = inspect.SettingValues(ctx, path, raw, pointers, c.Limits)
		} else {
			values, err = inspect.SelectJSONValues(ctx, raw, pointers, c.Limits)
		}
		if err != nil {
			return err
		}
		for i, value := range values {
			var b strings.Builder
			if compact {
				fmt.Fprintf(&b, "%q\n", path)
			} else if ext == ".ini" {
				fmt.Fprintf(&b, "\nFile %q (literal INI value for %q)\n", path, pointers[i])
			} else {
				fmt.Fprintf(&b, "\nFile %q (only JSON pointer %q)\n", path, pointers[i])
			}
			if err := quoteEvidence(&b, value, c.Limits); err != nil {
				return err
			}
			add(b.String())
		}
		return nil
	}
	results, err := inspect.ManifestRanges(ctx, path, raw, pointers)
	if err != nil {
		return err
	}
	for i, spans := range results {
		var b strings.Builder
		for j, span := range spans {
			switch {
			case j > 0:
				fmt.Fprintf(&b, "L%d-%d\n", span.First, span.Last)
			case compact:
				fmt.Fprintf(&b, "%q:%d-%d\n", path, span.First, span.Last)
			default:
				fmt.Fprintf(&b, "\nFile %q (source for %q, lines %d-%d)\n", path, pointers[i], span.First, span.Last)
			}
			// Exclude just the line terminator supplied by the framing.
			lines := strings.TrimSuffix(string(raw[span.Start:span.End]), "\n")
			if err := quoteEvidence(&b, lines, c.Limits); err != nil {
				return err
			}
			if strings.HasSuffix(lines, "\n") {
				b.WriteByte('\n')
			}
		}
		add(b.String())
	}
	return nil
}
