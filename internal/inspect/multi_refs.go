package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"

	"tokensaver/internal/condense"
)

// MultiReferences merges literal mentions of several identifiers into
// disjoint excerpts. In source mode every name must also have a recognized
// declaration, possibly in a different file from its uses.
func MultiReferences(ctx context.Context, root *os.Root, names []string, source bool, limits condense.Limits) (string, error) {
	return multiReferences(ctx, root, names, source, false, limits)
}

// CompareBehavior keeps the same excerpts as an implementation comparison,
// including same-file call chains and directly referenced module bindings.
func CompareBehavior(ctx context.Context, root *os.Root, names []string, limits condense.Limits) (string, error) {
	return multiReferences(ctx, root, names, true, true, limits)
}

func multiReferences(ctx context.Context, root *os.Root, names []string, source, behavior bool, limits condense.Limits) (string, error) {
	if len(names) < 2 || len(names) > 8 {
		return "", errors.New("expected 2–8 distinct identifiers")
	}
	found := make(map[string]bool, len(names))
	for _, name := range names {
		if len(name) > 128 || !entryName.MatchString(name) {
			return "", errors.New("expected an identifier of 1–128 bytes")
		}
		if _, duplicate := found[name]; duplicate {
			return "", fmt.Errorf("duplicate identifier %q", name)
		}
		found[name] = false
	}
	var out records
	err := walkSource(ctx, root, "", func(path, lang string, data []byte) error {
		var matches []string
		for _, name := range names {
			if bytes.Contains(data, []byte(name)) {
				matches = append(matches, name)
				if !source {
					found[name] = true
				}
			}
		}
		if len(matches) == 0 {
			return nil
		}
		var spans []Symbol
		if source {
			var list []Symbol
			var err error
			f := relatedFile{path: path, lang: lang, data: data}
			if behavior {
				f.bindings = new(moduleBindings)
				err = f.load(ctx, found)
				list = f.symbols
			} else {
				list, err = parseLanguage(ctx, path, lang, data)
			}
			if err != nil {
				return fmt.Errorf("%q: %w", path, err)
			}
			entries := map[string]bool{}
			for _, sym := range list {
				if _, wanted := found[sym.Name]; !wanted {
					continue
				}
				if sym.Start < 0 || sym.Start >= sym.End || sym.End > len(data) {
					return fmt.Errorf("invalid declaration range in %q", path)
				}
				if behavior && (sym.Kind == "func" || sym.Kind == "component") {
					entries[sym.Name] = true
				} else {
					spans = append(spans, sym)
				}
				found[sym.Name] = true
			}
			if len(entries) > 0 {
				helpers := f.helperSpans(ctx, entries)
				if err := ctx.Err(); err != nil {
					return err
				}
				if len(helpers) == 0 {
					return fmt.Errorf("unable to collect helpers for %q", path)
				}
				spans = append(spans, helpers...)
				spans = f.bindings.include(data, spans)
			}
		}
		// Include literal lines even if this file declares only a subset of
		// the names. One sweep merges overlapping declarations and mentions.
		ranges := declarationLines(ctx, matches, data, spans)
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(ranges) == 0 {
			return ErrBudget
		}
		for _, r := range ranges {
			body := bytes.TrimSuffix(data[r.Start:r.End], []byte("\n"))
			if err := out.add(fmt.Sprintf("%q:%d-%d\n%s", path, r.First, r.Last, body), limits); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	for _, name := range names {
		if !found[name] {
			if source {
				return "", fmt.Errorf("no recognized declaration for %q in indexed source", name)
			}
			return "", fmt.Errorf("no literal match for %q in indexed source", name)
		}
	}
	return out.String(), nil
}
