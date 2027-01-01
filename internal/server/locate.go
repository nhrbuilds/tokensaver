package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

// LocateArgs selects literal occurrences in the same source scope as refs.
// Counts are matching lines, not occurrences. Columns requests excerpts.
type LocateArgs struct {
	Path, Language               string
	Terms                        []string
	Counts, Summary, IncludeDeps bool
	Columns                      int
}

type matchLines struct {
	files, total, count, first, last int
	ranges                           strings.Builder
}

func (m *matchLines) flush() {
	if m.first == 0 {
		return
	}
	if m.ranges.Len() > 0 {
		m.ranges.WriteByte(',')
	}
	m.ranges.WriteString(strconv.Itoa(m.first))
	if m.last != m.first {
		m.ranges.WriteByte('-')
		m.ranges.WriteString(strconv.Itoa(m.last))
	}
	m.first, m.last = 0, 0
}

func (m *matchLines) hit(n int, locations bool) {
	if m.count == 0 {
		m.files++
	}
	m.total++
	m.count++
	if !locations {
		return
	}
	if n != m.last+1 {
		m.flush()
	}
	if m.first == 0 {
		m.first = n
	}
	m.last = n
}

// A group keeps the directory and every quoted basename on one short line.
// Paging can therefore split between groups without orphaning a filename.
type locationGroup struct {
	dir, first, suffix, row string
}

func (g *locationGroup) flush(write func(string) error) error {
	if g.first == "" {
		return nil
	}
	row := g.row
	if row == "" {
		row = strconv.Quote(g.first) + g.suffix
	}
	*g = locationGroup{}
	return write(row)
}

func (g *locationGroup) add(path, suffix string, write func(string) error) error {
	dir := path[:strings.LastIndexByte(path, '/')+1]
	if dir == g.dir && g.first != "" {
		row := g.row
		if row == "" {
			row = "in " + strconv.Quote(dir) + " " + strconv.Quote(g.first[len(dir):]) + g.suffix
		}
		tail := " " + strconv.Quote(path[len(dir):]) + suffix
		if len(row)+len(tail) <= 320 {
			g.row = row + tail
			return nil
		}
	}
	if err := g.flush(write); err != nil {
		return err
	}
	if utf8.RuneCountInString(dir) < 12 || len(path)+len(suffix) > 300 {
		return write(strconv.Quote(path) + suffix)
	}
	g.dir, g.first, g.suffix = dir, path, suffix
	return nil
}

// Locate completes the walk before releasing any evidence. Only the current
// file's line runs and the bounded response are retained.
func (c Config) Locate(ctx context.Context, q LocateArgs) (string, error) {
	return c.locate(ctx, q, c.Limits.Chars >= 400)
}

func (c Config) locate(ctx context.Context, q LocateArgs, groupPaths bool) (string, error) {
	if q.Columns < 0 || q.Columns > 1024 || q.Counts && q.Summary ||
		(q.Counts || q.Summary) && q.Columns != 0 {
		return "", badArguments(errors.New("choose a summary, counts or excerpts with 1–1024 surrounding characters"))
	}
	if len(q.Terms) < 1 || len(q.Terms) > 8 {
		return "", badArguments(errors.New("locate requires one to eight distinct literals"))
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	stats := make([]matchLines, len(q.Terms))
	var body strings.Builder
	var file string
	var group locationGroup
	multi := len(stats) > 1
	common := 0
	left, lines := c.Limits.Chars, c.Limits.Lines
	write := func(row string) error {
		left -= utf8.RuneCountInString(row) + 1
		lines--
		if left < 0 || lines < 0 {
			return inspect.ErrBudget
		}
		body.WriteByte('\n')
		body.WriteString(row)
		return nil
	}
	finish := func() error {
		if file == "" {
			return nil
		}
		if q.Summary || q.Columns > 0 {
			all := true
			for i := range stats {
				if stats[i].count == 0 {
					all = false
				}
				stats[i].count = 0
			}
			if q.Summary && multi && all {
				common++
				return write(strconv.Quote(file))
			}
			return nil
		}
		var b strings.Builder
		for i := range stats {
			m := &stats[i]
			if m.count == 0 {
				continue
			}
			if multi {
				fmt.Fprintf(&b, " %d", i+1)
			}
			b.WriteByte(':')
			if q.Counts {
				b.WriteString(strconv.Itoa(m.count))
			} else {
				m.flush()
				b.WriteString(m.ranges.String())
				m.ranges.Reset()
			}
			m.count = 0
		}
		if !groupPaths {
			return write(strconv.Quote(file) + b.String())
		}
		return group.add(file, b.String(), write)
	}
	err = inspect.VisitMatches(ctx, root, q.Path, q.Language, q.IncludeDeps, q.Terms, func(path string, n int, row []byte, indices []int) error {
		if file != path {
			if err := finish(); err != nil {
				return err
			}
			file = path
			if q.Columns > 0 {
				if err := write(strconv.Quote(file)); err != nil {
					return err
				}
			}
		}
		for _, i := range indices {
			stats[i].hit(n, !q.Counts && !q.Summary && q.Columns == 0)
			if stats[i].ranges.Len() > left {
				return inspect.ErrBudget
			}
		}
		if q.Columns == 0 {
			return nil
		}
		// A window must never split a possible credential and bypass the check.
		if holdsCredential(string(row)) {
			return errSensitive
		}
		if strings.ContainsFunc(string(row), func(r rune) bool { return r != '\t' && unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) {
			return errors.New("unsafe control in matching line")
		}
		spans, err := inspect.ColumnWindows(ctx, row, q.Terms, q.Columns, lines)
		if err != nil {
			return err
		}
		if len(spans) == 0 {
			return errors.New("missing excerpt")
		}
		for _, span := range spans {
			if span.End-span.Start > left*4 {
				return inspect.ErrBudget
			}
			label := fmt.Sprintf("%d:", n)
			if span.Start != 0 || span.End != len(row) {
				label = fmt.Sprintf("%d B%d-%d/%d:", n, span.Start+1, span.End, len(row))
			}
			if err := write(label + string(row[span.Start:span.End])); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := finish(); err != nil {
		return "", err
	}
	if err := group.flush(write); err != nil {
		return "", err
	}
	var header strings.Builder
	header.WriteString("Indexed source")
	if q.IncludeDeps {
		header.WriteString(" + dependencies/builds")
	}
	switch {
	case q.Summary:
		header.WriteString(" · matching line totals")
	case q.Counts:
		header.WriteString(" · matching line counts")
	case q.Columns > 0:
		fmt.Fprintf(&header, " · excerpts ±%d chars · line Bfirst-last/bytes (1-based)", q.Columns)
	default:
		header.WriteString(" · matching lines (1-based)")
	}
	for i := range stats {
		if multi {
			fmt.Fprintf(&header, "\n%d %q", i+1, q.Terms[i])
		}
		fmt.Fprintf(&header, ": files=%d lines=%d", stats[i].files, stats[i].total)
	}
	if q.Summary && multi {
		fmt.Fprintf(&header, "\nFiles containing all terms (%d)", common)
	}
	text := header.String() + body.String()
	if !fits(text, c.Limits) {
		return "", inspect.ErrBudget
	}
	if holdsCredential(text) {
		return "", errSensitive
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return text, nil
}

// locatePath accepts an absolute path inside the root as its relative form,
// as read does, and refuses a single file: read and select search those. The
// scope check that follows still applies to the result.
func (c Config) locatePath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(c.Root, path)
		if err != nil || !filepath.IsLocal(rel) && rel != "." {
			return "", badArguments(errors.New("locate path must be inside the project"))
		}
		path = filepath.ToSlash(rel)
	}
	if path == "." {
		return "", nil
	}
	if root, err := os.OpenRoot(c.Root); err == nil {
		info, err := root.Lstat(filepath.FromSlash(path))
		root.Close()
		if err == nil && info.Mode().IsRegular() {
			return "", badArguments(errors.New("locate searches source directories, not one file"))
		}
	}
	return path, nil
}

func (c Config) locateResult(ctx context.Context, a CondenseInput) (string, error) {
	if !c.InspectTools || c.BatchOnly {
		return "", opDisabled("locate")
	}
	if a.Match != "" && a.Args != nil || a.Cache || a.Command != "" || a.Source || a.Task != "" ||
		a.Diagnostics || len(a.Files) > 0 || a.StripNoise != nil || a.Timeout != nil ||
		a.Period != "" || a.Date != "" || a.By != "" || a.Global {
		return "", badArguments(errors.New("locate accepts match or args, optional path, language, mode and output limits"))
	}
	path, err := c.locatePath(a.Path)
	if err != nil {
		return "", err
	}
	q := LocateArgs{Path: path, Language: a.Language, Terms: a.Args}
	if a.Match != "" {
		q.Terms = []string{a.Match}
	}
	mode := a.Name
	if mode == "deps" {
		q.IncludeDeps = true
		mode = ""
	} else if mode == "deps-counts" || mode == "deps-summary" || mode == "deps-columns" {
		q.IncludeDeps = true
		mode = strings.TrimPrefix(mode, "deps-")
	}
	if a.Context != nil && mode != "columns" {
		return "", badArguments(errors.New("locate context is in characters and requires name=columns. For lines around a match in one file use read with path, match and context"))
	}
	switch mode {
	case "":
	case "summary":
		q.Summary = true
	case "counts":
		q.Counts = true
	case "columns":
		if a.Context == nil || *a.Context < 1 {
			return "", badArguments(errors.New("set context to 1–1024 surrounding characters"))
		}
		q.Columns = *a.Context
	default:
		return "", badArguments(errors.New("locate accepts counts, columns, summary or no name (deps alone or as a prefix with a dash includes dependencies)"))
	}
	fresh := c
	if a.Since != "" {
		fresh.Limits = condense.Limits{Chars: 262144, Lines: 10000}
	}
	text, err := fresh.locate(ctx, q, c.Limits.Chars >= 400)
	if errors.Is(err, inspect.ErrBudget) {
		if a.Since == "" {
			return "", fmt.Errorf("%w (try since=page or a narrower path)", err)
		}
		return "", fmt.Errorf("%w (try a narrower path or fewer literals)", err)
	}
	if err != nil || a.Since == "" {
		return text, err
	}
	return c.resultPage(ctx, text, a.Since, []any{"locate-v1", c.Root, q, c.Limits.Chars, c.Limits.Lines})
}
