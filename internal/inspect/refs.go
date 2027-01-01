package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// References reports literal matches in the indexed scope, including comments,
// definitions and strings. A containing declaration is a navigation hint only.
func References(ctx context.Context, root *os.Root, language, name string, store *cache.Store, limits condense.Limits) (string, error) {
	return references(ctx, root, language, name, store, limits, false)
}

// SourceReferences adds matching declarations to literal references in
// one walk. Both views use the same file bytes and parsed symbols.
func SourceReferences(ctx context.Context, root *os.Root, name string, limits condense.Limits) (string, error) {
	return references(ctx, root, "", name, nil, limits, true)
}

func references(ctx context.Context, root *os.Root, language, name string, store *cache.Store, limits condense.Limits, source bool) (string, error) {
	if name == "" || len(name) > 512 || strings.ContainsAny(name, "\r\n\x00") {
		return "", errors.New("refs requires a single-line name of 1–512 bytes")
	}
	needle := []byte(name)
	var out referenceOutput
	err := walkSource(ctx, root, language, func(path, lang string, data []byte) error {
		if !bytes.Contains(data, needle) {
			return nil
		}
		list, err := symbols(ctx, path, lang, data, store)
		if err != nil {
			return fmt.Errorf("%q: %w", path, err)
		}
		if source {
			// Preserve every literal mention including comments, overloads
			// and same-line uses. Files without declarations retain scope hints.
			names := []string{name}
			ranges := declarationRanges(ctx, names, names, data, list)
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(ranges) != 0 {
				for _, r := range ranges {
					body := bytes.TrimSuffix(data[r.Start:r.End], []byte("\n"))
					if err := out.add(fmt.Sprintf("%q:%d-%d\n%s", path, r.First, r.Last, body), limits); err != nil {
						return err
					}
				}
				return nil
			}
		}
		// Use a containing declaration only when it covers the first and last
		// match on the line. A line with several matches appears exactly once.
		lineNo, offset := 0, 0
		previousScope := -2
		for line := range bytes.SplitSeq(data, []byte("\n")) {
			lineNo++
			first := bytes.Index(line, needle)
			start := offset
			offset += len(line) + 1
			if first < 0 {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			last := bytes.LastIndex(line, needle) + len(needle)
			scope := -1
			span := len(data) + 1
			for i, s := range list {
				if s.Start <= start+first && s.End >= start+last && s.End-s.Start < span {
					span = s.End - s.Start
					scope = i
				}
			}
			// An indented line continues the same file and declaration.
			// A change of either always prints a fresh location.
			prefix := fmt.Sprintf("  %d", lineNo)
			if scope != previousScope {
				prefix = fmt.Sprintf("%q:%d", path, lineNo)
				if scope >= 0 {
					s := list[scope]
					prefix += fmt.Sprintf(" in %q[%d-%d]", s.Name, s.First, s.Last)
				}
			}
			previousScope = scope
			if err := out.add(fmt.Sprintf("%s: %s", prefix, bytes.TrimSuffix(line, []byte("\r"))), limits); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return out.finish(limits)
}

// Keep counting after the first overflow so the caller can choose between
// narrowing and retrying once. records.add never retains over-budget text.
// Stop at the CLI ceiling instead of walking the rest of a very large tree.
type referenceOutput struct{ records }

func (r *referenceOutput) add(text string, limits condense.Limits) error {
	err := r.records.add(text, limits)
	if errors.Is(err, ErrBudget) && r.chars <= 262144 && r.lines <= 10000 {
		return nil
	}
	return err
}

func (r *referenceOutput) finish(limits condense.Limits) (string, error) {
	if r.lines == 0 {
		return "", errors.New("no literal match in the indexed source scope")
	}
	if r.chars > limits.Chars || r.lines > limits.Lines {
		return "", fmt.Errorf("%w (need %d chars, %d lines)", ErrBudget, r.chars, r.lines)
	}
	return r.String(), nil
}
