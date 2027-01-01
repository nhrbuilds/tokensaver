package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/analytics"
	"tokensaver/internal/inspect"
)

// Select reads each distinct path once, preserving input file order and
// source order within a file. Combining selections never implies a cache hit.
func (c Config) Select(ctx context.Context, files []CondenseFile, scope bool) (string, error) {
	return c.SelectExcept(ctx, files, scope, "")
}

// SelectExcept adds every line outside an explicit whole-line exclusion.
// Literal hits and ranges override the exclusion. No implicit noise removal.
func (c Config) SelectExcept(ctx context.Context, files []CondenseFile, scope bool, exclude string) (string, error) {
	return c.selectFiles(ctx, files, inspect.Selection{Scope: scope, Exclude: exclude}, false)
}

// SelectColumns is an explicit excerpt request. Normal selections retain
// complete lines, even when a single line exceeds the budget.
func (c Config) SelectColumns(ctx context.Context, paths, matches []string, columns int) (string, error) {
	if columns < 1 || columns > 1024 || len(matches) < 1 || len(matches) > 8 || len(paths) == 0 || len(paths) > maxBatch/len(matches) {
		err := errors.New("columns requires 1–1024 surrounding characters, 1–8 literals and at most 16 file selectors")
		if len(paths) == 1 {
			if call, wider := c.columnCallFor(paths[0], matches, &columns); call != "" {
				err = fmt.Errorf("%w. %s", err, columnOffer(call, wider))
			}
		}
		return "", badArguments(err)
	}
	var files []CondenseFile
	for _, path := range paths {
		for _, match := range matches {
			files = append(files, CondenseFile{Path: path, Match: match})
		}
	}
	return c.selectFiles(ctx, files, inspect.Selection{Columns: columns}, false)
}

// SelectDuplicates compares nonblank lines independently in each path.
func (c Config) SelectDuplicates(ctx context.Context, paths []string, radius int) (string, error) {
	files := make([]CondenseFile, len(paths))
	for i, path := range paths {
		files[i].Path = path
	}
	return c.selectFiles(ctx, files, inspect.Selection{Duplicates: true, Context: radius}, false)
}

// MCP callers already have the exclusion in their request. Keep the CLI
// output self-contained when it is saved or sent as a standalone prompt.
func (c Config) selectFiles(ctx context.Context, files []CondenseFile, options inspect.Selection, concise bool) (string, error) {
	scope, exclude := options.Scope, options.Exclude
	if len(files) == 0 || len(files) > maxBatch || c.Limits.Strip {
		return "", badArguments(errors.New("select requires 1–16 exact file selectors without noise stripping"))
	}
	groups := map[string]*inspect.Selection{}
	var paths []string
	hasMatch := false
	for i, f := range files {
		if f.Path == "" || f.Since != nil || f.MaxLines != 0 || f.MaxChars != 0 {
			return "", badArguments(fmt.Errorf("selector %d needs a path, set limits and since on the whole selection", i+1))
		}
		if err := checkPathLength(fmt.Sprintf("selector %d path", i+1), f.Path); err != nil {
			return "", err
		}
		g := groups[f.Path]
		if g == nil {
			copyOfOptions := options
			g = &copyOfOptions
			groups[f.Path] = g
			paths = append(paths, f.Path)
		}
		switch {
		case f.Match != "" && f.StartLine == nil && f.EndLine == nil:
			hasMatch = true
			radius := 0
			if f.Context != nil {
				if scope {
					return "", badArguments(errors.New("choose source or context for selection"))
				}
				radius = *f.Context
			}
			if len(g.Matches) != 0 && radius != g.Context {
				return "", badArguments(errors.New("use the same context for all matches in one file"))
			}
			g.Context = radius
			g.Matches = append(g.Matches, f.Match)
		case f.Match == "" && f.Context == nil && f.StartLine != nil && f.EndLine != nil:
			g.Ranges = append(g.Ranges, inspect.LineSpan{First: *f.StartLine, Last: *f.EndLine})
		case (options.Duplicates || exclude != "") && f.Match == "" && f.Context == nil && f.StartLine == nil && f.EndLine == nil:
			// Exclusion and duplicate checks can each stand alone.
		default:
			return "", badArguments(fmt.Errorf("selector %d needs a literal match or both line endpoints", i+1))
		}
	}
	if scope && !hasMatch {
		return "", badArguments(errors.New("source requires at least one literal"))
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var b strings.Builder
	chars, lines := c.Limits.Chars, c.Limits.Lines
	emit := func(s string, n int) error {
		chars -= utf8.RuneCountInString(s)
		lines -= n
		if chars < 0 || lines < 0 {
			return inspect.ErrBudget
		}
		b.WriteString(s)
		return nil
	}
	for _, path := range paths {
		local := path
		if filepath.IsAbs(path) {
			local, err = filepath.Rel(c.Root, path)
			if err != nil {
				return "", err
			}
		}
		data, err := inspect.ReadSource(ctx, root, local)
		if err != nil {
			return "", fileError(path, err)
		}
		ranges, missing, err := groups[path].Select(ctx, local, data, lines)
		if err != nil {
			return "", fmt.Errorf("%q: %w", path, err)
		}
		header := fmt.Sprintf("%q\n", path)
		headerLines := 1
		if options.Columns > 0 {
			header = fmt.Sprintf("%q excerpts ±%d chars, 1-based line and byte ranges/line bytes\n", path, options.Columns)
		}
		if exclude != "" || options.Duplicates {
			total := bytes.Count(data, []byte{'\n'})
			if len(data) > 0 && data[len(data)-1] != '\n' {
				total++
			}
			omitted := total
			for _, span := range ranges {
				omitted -= span.Last - span.First + 1
			}
			if options.Duplicates {
				header = fmt.Sprintf("%q repeated nonblank lines + diagnostics, context %d (%d/%d lines shown)\n", path, options.Context, total-omitted, total)
			} else if concise {
				header = fmt.Sprintf("%q excluded %d/%d lines\n", path, omitted, total)
			} else {
				header += fmt.Sprintf("%d of %d lines excluded by %q\n", omitted, total, exclude)
				headerLines++
			}
		}
		if scope && len(groups[path].Matches) > 0 && exclude == "" && !options.Duplicates && options.Columns == 0 {
			total := bytes.Count(data, []byte{'\n'})
			if len(data) > 0 && data[len(data)-1] != '\n' {
				total++
			}
			omitted := total
			for _, span := range ranges {
				omitted -= span.Last - span.First + 1
			}
			if omitted > 0 {
				header += fmt.Sprintf("%d of %d lines excluded by source scope\n", omitted, total)
				headerLines++
			}
		}
		if err := emit(header, headerLines); err != nil {
			return "", err
		}
		if len(missing) > 0 {
			if err := emit(fmt.Sprintf("no match for literal %v\n", missing), 1); err != nil {
				return "", err
			}
		}
		for _, r := range ranges {
			if options.Columns > 0 {
				// Check the original lines before cutting out an excerpt so a
				// boundary cannot split a credential and hide it from the scanner.
				if holdsCredential(string(data[r.Start:r.End])) {
					return "", errSensitive
				}
				number := r.First
				for line := range bytes.SplitAfterSeq(data[r.Start:r.End], []byte{'\n'}) {
					if len(line) == 0 {
						break
					}
					if bytes.HasSuffix(line, []byte{'\n'}) {
						line = bytes.TrimSuffix(line[:len(line)-1], []byte{'\r'})
					}
					spans, err := inspect.ColumnWindows(ctx, line, groups[path].Matches, options.Columns, lines)
					if err != nil {
						return "", err
					}
					if len(spans) == 0 {
						return "", errors.New("no column match on selected line")
					}
					for _, span := range spans {
						if span.End-span.Start > 4*chars {
							return "", inspect.ErrBudget
						}
						row := fmt.Sprintf("L%d B%d-%d/%d: %s\n", number, span.Start+1, span.End, len(line), line[span.Start:span.End])
						if err := emit(row, 1); err != nil {
							return "", err
						}
					}
					number++
				}
				continue
			}
			suffix := ""
			if data[r.End-1] != '\n' {
				suffix = " (no final LF)"
			}
			label := fmt.Sprintf("L%d-%d%s\n", r.First, r.Last, suffix)
			if concise && exclude != "" && r.First == r.Last {
				label = fmt.Sprintf("L%d%s\n", r.First, suffix)
			}
			if err := emit(label, 1); err != nil {
				return "", err
			}
			if c.InspectTools && !c.BatchOnly && r.First == r.Last && r.End-r.Start > c.Limits.Chars && utf8.RuneCount(data[r.Start:r.End]) > c.Limits.Chars {
				return "", fmt.Errorf("%w. %s", inspect.ErrBudget, columnHint)
			}
			if r.End-r.Start > chars*4 {
				return "", inspect.ErrBudget
			}
			if err := emit(string(data[r.Start:r.End]), r.Last-r.First+1); err != nil {
				return "", err
			}
			if suffix != "" {
				if err := emit("\n", 0); err != nil {
					return "", err
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if (scope || options.Columns > 0 || options.Duplicates || exclude != "") && holdsCredential(b.String()) {
		return "", errSensitive
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		// Neither a whole file nor an imagined search loop is a fair baseline.
		// Only an exact recheck can be compared with its own fresh rendering.
		e.Original = int64(b.Len())
		e.Comparable = true
		e.SavedCalls = len(paths) - 1
	}
	return b.String(), nil
}

func (c Config) selectResult(ctx context.Context, a CondenseInput) (string, error) {
	if !c.InspectTools || c.BatchOnly {
		return "", opDisabled("select")
	}
	// A large context means characters, a mode a model reached for in a live
	// trial without naming it.
	if a.Op == "select" && a.Name == "" && a.Context != nil && *a.Context > 20 {
		err := errors.New("context counts lines, 0 to 20")
		if call, wider := c.columnCallFor(a.Path, columnLiterals(a.Name, a.Match, a.Args), a.Context); call != "" {
			err = fmt.Errorf("%w. %s", err, columnOffer(call, wider))
		}
		return "", badArguments(err)
	}
	if a.Op == "select" && (a.Name == "values" || a.Name == "capture") {
		if a.Context != nil || a.StartLine != nil || a.EndLine != nil ||
			a.Match != "" || a.Files != nil || a.Since != "" || a.Source || a.Language != "" ||
			a.Command != "" || a.Cache || a.Task != "" || a.Diagnostics || a.Timeout != nil ||
			a.Global || a.Period != "" || a.Date != "" || a.By != "" {
			return "", badArguments(fmt.Errorf("select %s accepts args, optional limits or view and a path for capture only", a.Name))
		}
		if a.Name == "capture" {
			return c.SelectCaptures(ctx, a.Path, a.Args)
		}
		// Some agents repeat the working directory in path. Never
		// reinterpret that as permission to change the selected root.
		if a.Path != "" && a.Path != "." && a.Path != c.Root {
			return "", badArguments(errors.New("omit path for values, use project-relative file#/path selectors in args"))
		}
		return c.SelectValues(ctx, a.Args)
	}
	if a.Op == "select" && (a.Name == "columns" || a.Name == "duplicates" || a.Name == "changes") {
		if a.Path == "" || a.Cache || a.Command != "" || a.StartLine != nil || a.EndLine != nil || a.Source || a.Diagnostics || len(a.Files) > 0 {
			return "", badArguments(errors.New("use a single path with columns, duplicates or changes"))
		}
		fresh := c
		if a.Since != "" {
			fresh.Limits.Chars, fresh.Limits.Lines = 262144, 10000
		}
		var text string
		var err error
		var query []any
		if a.Name == "changes" {
			if a.Context != nil {
				return "", badArguments(errors.New("use changes with args containing exact Git paths, without context"))
			}
			text, err = fresh.SelectChanges(ctx, a.Path, a.Args, a.Match)
			query = []any{"changes-page-v1", c.Root, a.Path, a.Args, a.Match}
		} else if a.Name == "columns" {
			if a.Context == nil || a.Match != "" && len(a.Args) > 0 {
				err := errors.New("column excerpts require context in characters and match or args, not both")
				if call, wider := c.columnCallFor(a.Path, columnLiterals(a.Name, a.Match, a.Args), a.Context); call != "" {
					err = fmt.Errorf("%w. %s", err, columnOffer(call, wider))
				}
				return "", badArguments(err)
			}
			names := a.Args
			if a.Match != "" {
				names = []string{a.Match}
			}
			text, err = fresh.SelectColumns(ctx, []string{a.Path}, names, *a.Context)
			query = []any{"columns-page-v1", c.Root, a.Path, names, *a.Context}
		} else {
			if a.Match != "" || len(a.Args) > 0 {
				return "", badArguments(errors.New("duplicate selection requires a single path and optional context"))
			}
			radius := 0
			if a.Context != nil {
				radius = *a.Context
			}
			text, err = fresh.SelectDuplicates(ctx, []string{a.Path}, radius)
			query = []any{"duplicates-page-v1", c.Root, a.Path, radius}
		}
		if a.Since == "" && errors.Is(err, inspect.ErrBudget) {
			return "", fmt.Errorf("%w (for paged select retry with since=page)", err)
		}
		if err != nil || a.Since == "" {
			return text, err
		}
		return c.resultPage(ctx, text, a.Since, append(query, c.Limits.Chars, c.Limits.Lines))
	}
	if a.Cache || a.Name != "" || a.Command != "" {
		return "", badArguments(errors.New("use select with path and literal args or with files, without cache"))
	}
	exclude := ""
	if a.Op == "except" {
		if a.Match == "" || len(a.Files) > 0 || a.Source || a.Diagnostics {
			return "", badArguments(errors.New("except requires path and match (whole-line Go regexp), optional literal args or range"))
		}
		if a.Context != nil && len(a.Args) == 0 {
			return "", badArguments(errors.New("except excludes whole lines matching a regex. Remove context or add literal args to keep matching windows. To find a literal use read with match. " + columnHint))
		}
		exclude, a.Match = a.Match, ""
	}
	files := a.Files
	if len(files) > 0 {
		if a.Path != "" || a.Match != "" || len(a.Args) > 0 || a.StartLine != nil || a.EndLine != nil || a.Context != nil {
			return "", badArguments(errors.New("set paths and selectors inside files only"))
		}
	} else {
		names := a.Args
		if a.Match != "" {
			if len(names) > 0 {
				if slices.Contains(a.Args, "columns") {
					if call, wider := c.columnCallFor(a.Path, columnLiterals(a.Name, a.Match, a.Args), a.Context); call != "" {
						return "", badArguments(fmt.Errorf("choose match or args. columns is a mode, set with name. %s", columnOffer(call, wider)))
					}
				}
				return "", badArguments(errors.New("choose match or args"))
			}
			names = []string{a.Match}
		}
		if len(names) > 8 || a.Context != nil && len(names) == 0 {
			return "", badArguments(errors.New("expected at most eight literals, context requires literals"))
		}
		for _, m := range names {
			if m == "" {
				return "", badArguments(errors.New("literal matches must be nonempty"))
			}
			files = append(files, CondenseFile{Path: a.Path, Match: m, Context: a.Context})
		}
		if a.StartLine != nil || a.EndLine != nil {
			files = append(files, CondenseFile{Path: a.Path, StartLine: a.StartLine, EndLine: a.EndLine})
		}
	}
	if exclude != "" && len(files) == 0 {
		files = []CondenseFile{{Path: a.Path}}
	}
	if a.Since != "" {
		return c.SelectPage(ctx, files, a.Source, a.Since, exclude)
	}
	text, err := c.selectFiles(ctx, files, inspect.Selection{Scope: a.Source, Exclude: exclude}, true)
	if errors.Is(err, inspect.ErrBudget) {
		return "", fmt.Errorf("%w (for paged %s retry with since=page)", err, a.Op)
	}
	return text, err
}
