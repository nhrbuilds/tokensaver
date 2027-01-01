package inspect

import (
	"bytes"
	"context"
	"go/parser"
	"go/token"
	"maps"
	"slices"
)

// SourceRange addresses whole lines in the same bytes used by the parser.
// Byte offsets are half-open, line numbers are one-based and inclusive.
type SourceRange struct {
	Start, End, First, Last int
}

// DeclarationRanges keeps all matching declarations, including overloads,
// and every other line containing any requested literal, in file order.
// A nil result asks the caller to use the entire file instead.
func DeclarationRanges(ctx context.Context, path string, names []string, data []byte) []SourceRange {
	return PairedDeclarationRanges(ctx, path, names, names, data)
}

// PairedDeclarationRanges requires the declarations assigned to this file.
// Also keep all matching declarations and literal uses of the other names,
// including cross-file calls and overloads, from these same parsed bytes.
func PairedDeclarationRanges(ctx context.Context, path string, required, names []string, data []byte) []SourceRange {
	lang := languageOf(path)
	if ctx.Err() != nil || lang == "" || len(required) == 0 || len(required) > len(names) || validateScopeNames(names) != nil {
		return nil
	}
	for _, name := range required {
		if !slices.Contains(names, name) || !bytes.Contains(data, []byte(name)) {
			return nil
		}
	}
	list, err := parseLanguage(ctx, path, lang, data)
	if err != nil {
		return nil
	}
	return declarationRanges(ctx, required, names, data, list)
}

// CallerRanges keeps every literal mention with enclosing functions,
// including recursive callers. Type declarations can span most of a file.
// Include their matching lines, without including unrelated method bodies.
// No usable index or any absent literal requests a whole-file fallback.
func CallerRanges(ctx context.Context, path string, names []string, data []byte) []SourceRange {
	lang := languageOf(path)
	if ctx.Err() != nil || lang == "" || validateScopeNames(names) != nil {
		return nil
	}
	for _, name := range names {
		if !bytes.Contains(data, []byte(name)) {
			return nil
		}
	}
	list, err := parseLanguage(ctx, path, lang, data)
	if err != nil || !slices.ContainsFunc(list, func(s Symbol) bool { return s.Kind == "func" || s.Kind == "component" }) {
		return nil
	}
	scopes, err := scopeRanges(ctx, names, data, list)
	if err != nil || len(scopes) > 512 {
		return nil
	}
	return scopes
}

// HelperRanges keeps the entry declarations and literal mentions, plus
// possible helper declarations up to three calls away in this file only.
// A short Go preamble can also supply imports and package-level bindings.
// As with DeclarationRanges, nil requests a whole-file fallback.
func HelperRanges(ctx context.Context, path string, names []string, data []byte) []SourceRange {
	f := relatedFile{path: path, lang: languageOf(path), data: data}
	if ctx.Err() != nil || f.lang == "" || len(names) == 0 || len(names) > 8 {
		return nil
	}
	frontier := map[string]bool{}
	for _, name := range names {
		if len(name) > 128 || !entryName.MatchString(name) || !bytes.Contains(data, []byte(name)) {
			return nil
		}
		frontier[name] = true
	}
	if err := f.load(ctx, frontier); err != nil {
		return nil
	}
	spans := f.helperSpans(ctx, frontier)
	if len(spans) == 0 {
		return nil
	}
	return declarationLines(ctx, names, data, spans)
}

// helperSpans uses exactly the parsed bytes and call links of the entry
// declarations. All requested roots must be recognized in this file.
func (f *relatedFile) helperSpans(ctx context.Context, frontier map[string]bool) []Symbol {
	data := f.data
	seen := maps.Clone(frontier)
	found := map[string]bool{}
	var spans []Symbol
	for level := 0; level <= 3 && len(frontier) > 0; level++ {
		next := map[string]bool{}
		for _, sym := range f.symbols {
			if !frontier[sym.Name] || (sym.Kind != "func" && sym.Kind != "component") {
				continue
			}
			if ctx.Err() != nil || sym.Start < 0 || sym.Start >= sym.End || sym.End > len(data) {
				return nil
			}
			spans = append(spans, sym)
			if level == 0 {
				found[sym.Name] = true
			}
			if level < 3 && f.addCallees(sym, seen, next) != nil {
				return nil
			}
		}
		if level == 0 && len(found) != len(frontier) {
			return nil
		}
		frontier = next
	}
	// The Go index lists functions and types in file order. Only extend
	// through the first of them when that declaration was already selected.
	if f.lang == "go" && len(spans) > 0 && slices.Contains(spans, f.symbols[0]) {
		header := data[:f.symbols[0].Start]
		if len(header) <= 512 && bytes.Count(header, []byte("\n")) <= 24 {
			prefix, err := parser.ParseFile(token.NewFileSet(), f.path, header, parser.SkipObjectResolution)
			if err == nil && len(prefix.Decls) > 0 {
				spans = append(spans, Symbol{End: len(header)})
			}
		}
	}
	return spans
}

func declarationRanges(ctx context.Context, required, names []string, data []byte, list []Symbol) []SourceRange {
	found := make(map[string]bool)
	var spans []Symbol
	for _, sym := range list {
		if slices.Contains(names, sym.Name) {
			if sym.Start < 0 || sym.Start >= sym.End || sym.End > len(data) {
				return nil
			}
			spans = append(spans, sym)
			found[sym.Name] = true
		}
	}
	for _, name := range required {
		if !found[name] {
			return nil
		}
	}
	return declarationLines(ctx, names, data, spans)
}

func declarationLines(ctx context.Context, names []string, data []byte, spans []Symbol) []SourceRange {
	slices.SortFunc(spans, func(a, b Symbol) int { return a.Start - b.Start })
	// Sweep lines once. Match against byte offsets, including declarations
	// starting or ending mid-line. Never duplicate shared or nested lines.
	var ranges []SourceRange
	offset, lineNo, through := 0, 0, 0
	for line := range bytes.SplitAfterSeq(data, []byte("\n")) {
		if ctx.Err() != nil || len(ranges) > 512 {
			return nil
		}
		lineNo++
		start := offset
		offset += len(line)
		for len(spans) > 0 && spans[0].Start < offset {
			through = max(through, spans[0].End)
			spans = spans[1:]
		}
		if start >= through && !slices.ContainsFunc(names, func(name string) bool { return bytes.Contains(line, []byte(name)) }) {
			continue
		}
		if len(ranges) > 0 && ranges[len(ranges)-1].End == start {
			last := &ranges[len(ranges)-1]
			last.End, last.Last = offset, lineNo
		} else {
			ranges = append(ranges, SourceRange{start, offset, lineNo, lineNo})
		}
	}
	return ranges
}

// LineWindow is a one-based inclusive interval.
type LineWindow struct{ First, Last int }

// LineWindows includes five lines around each location. For log frames,
// also keep the complete innermost function when the parser identifies it.
// A failed build may contain invalid syntax, so retain the numbered window
// even when a declaration cannot be identified.
func LineWindows(ctx context.Context, path string, data []byte, locations []int, includeFunctions bool) []LineWindow {
	var symbols []Symbol
	if lang := languageOf(path); includeFunctions && lang != "" {
		symbols, _ = parseLanguage(ctx, path, lang, data)
	}
	windows := make([]LineWindow, 0, len(locations))
	for _, line := range locations {
		span := LineWindow{max(1, line-5), line + 5}
		width := len(data) + 1
		for _, s := range symbols {
			if s.Kind == "func" && s.First <= line && line <= s.Last && s.Last-s.First < width {
				span = LineWindow{max(1, min(line-5, s.First)), max(line+5, s.Last)}
				width = s.Last - s.First
			}
		}
		windows = append(windows, span)
	}
	slices.SortFunc(windows, func(a, b LineWindow) int { return a.First - b.First })
	return windows
}
