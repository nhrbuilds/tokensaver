package inspect

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"tokensaver/internal/condense"
	"tokensaver/internal/lazyre"
)

// Embedded scripts have independently parsed subtrees. Use literal candidate
// calls in their original byte ranges until the nested parser supplies links.
var callName = lazyre.New(`([\pL_$][\pL\pN_$]*)[[:space:]]*\(`)
var entryName = lazyre.New(`^[\pL_$][\pL\pN_$]*$`)

type relatedFile struct {
	path, lang string
	data       []byte
	symbols    []Symbol
	parsed     bool
	links      relatedLinks
	bindings   *moduleBindings
}

func (f *relatedFile) load(ctx context.Context, names map[string]bool) error {
	if f.parsed {
		return nil
	}
	// Only parse files mentioning a frontier name. A syntax error in an
	// unrelated file shouldn't invalidate the entire project lookup.
	for name := range names {
		if !bytes.Contains(f.data, []byte(name)) {
			continue
		}
		list, err := parseWithLinks(ctx, f.path, f.lang, f.data, &f.links, f.bindings)
		if err != nil {
			return fmt.Errorf("cannot inspect %q: %w", f.path, err)
		}
		if f.lang == "vue" || f.lang == "blade" || f.lang == "razor" {
			for at := 0; at < len(f.data); {
				m := callName.Regexp().FindSubmatchIndex(f.data[at:])
				if m == nil {
					break
				}
				f.links.add(at+m[2], at+m[3])
				at += m[1]
			}
		}
		// Nested calls can arrive in outermost-first order. Sort once so
		// that each selected declaration visits just its own call sites.
		slices.SortFunc(f.links, func(a, b relatedLink) int { return cmp.Compare(a.start, b.start) })
		f.parsed = true
		f.symbols = list
		break
	}
	return nil
}

// addCallees schedules each possible helper once, even through cycles or
// when several declarations with the same name share a call site.
func (f *relatedFile) addCallees(sym Symbol, seen, next map[string]bool) error {
	first, _ := slices.BinarySearchFunc(f.links, sym.Start, func(a relatedLink, at int) int { return cmp.Compare(a.start, at) })
	for _, link := range f.links[first:] {
		if link.start >= sym.End {
			break
		}
		if link.end > sym.End {
			continue
		}
		callee := string(f.data[link.start:link.end])
		if !seen[callee] {
			if len(seen) >= 256 {
				return errors.New("too many related names, lower the depth")
			}
			seen[callee] = true
			next[callee] = true
		}
	}
	return nil
}

// Related walks the same files as refs, reading each one once. Keep a bounded
// in-memory snapshot so deeper searches use exactly the same source bytes.
func Related(ctx context.Context, root *os.Root, language string, entries []string, depth int, limits condense.Limits) (string, error) {
	if len(entries) < 1 || len(entries) > 8 || depth < 0 || depth > 6 {
		return "", errors.New("related requires 1–8 function names and depth 0–6")
	}
	// All entries begin at distance zero. A shared helper is therefore
	// expanded with the greatest remaining depth of any path to it.
	seen, names, found := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, name := range entries {
		if len(name) > 128 || !entryName.MatchString(name) {
			return "", errors.New("expected a function name of 1–128 bytes")
		}
		seen[name], names[name] = true, true
	}
	var files []relatedFile
	size := 0
	err := walkSource(ctx, root, language, func(path, lang string, data []byte) error {
		size += len(data)
		if size > 16<<20 || len(files) >= 4096 {
			return errors.New("related search exceeds 16 MiB or 4096 files, narrow the root or language")
		}
		files = append(files, relatedFile{path: path, lang: lang, data: data})
		return nil
	})
	if err != nil {
		return "", err
	}
	var out records
	whole := 0
	for level := 0; level <= depth && len(names) > 0; level++ {
		next := map[string]bool{}
		for i := range files {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			f := &files[i]
			if err := f.load(ctx, names); err != nil {
				return "", err
			}
			for _, sym := range f.symbols {
				if (sym.Kind != "func" && sym.Kind != "component") || !names[sym.Name] {
					continue
				}
				if level == 0 {
					found[sym.Name] = true
				}
				body := f.data[sym.Start:sym.End]
				label := sym.Name
				if sym.Receiver != "" {
					label = sym.Receiver + "." + label
				}
				header := fmt.Sprintf("%q:%d-%d %s (depth %d)", f.path, sym.First, sym.Last, label, level)
				// A short single-declaration module often contains important
				// imports and exports. Preserve them with the body rather than
				// making the reader rediscover which helper was imported.
				if len(f.symbols) == 1 && len(f.data) <= 4096 && len(f.data)-len(body) <= 384 {
					header = fmt.Sprintf("%q: complete file (depth %d)", f.path, level)
					body = f.data
					whole++
				}
				if err := out.add(header, limits); err != nil {
					return "", err
				}
				if len(body) > limits.Chars*4 {
					return "", ErrBudget
				}
				if err := out.add(string(body), limits); err != nil {
					return "", err
				}
				if level < depth {
					if err := f.addCallees(sym, seen, next); err != nil {
						return "", err
					}
				}
			}
		}
		if level == 0 {
			for _, name := range entries {
				if !found[name] {
					return "", fmt.Errorf("no matching function or component for %q in indexed source", name)
				}
			}
		}
		names = next
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	view := strings.TrimSuffix(out.String(), "\n")
	if whole == len(files) {
		view = fmt.Sprintf("All %d indexed source files are included in full.\n%s", whole, view)
		if !fits(view, limits) {
			return "", ErrBudget
		}
	}
	return view, nil
}
