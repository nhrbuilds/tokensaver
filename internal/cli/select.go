package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/server"
)

// selectCLI asks for the same union in each named file. For different
// selectors by path, use select with files in the MCP interface.
func selectCLI(args []string) error {
	var c server.Config
	fs := flag.NewFlagSet("tokensaver select", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: tokensaver select [--exclude RE] [-m TEXT]... [-r FIRST-LAST]... [--scope | --context N] PATH ...")
		fmt.Fprintln(fs.Output(), "       tokensaver select --change GIT_PATH ... [-m TEXT] FILE.diff")
		fmt.Fprintln(fs.Output(), "       tokensaver select --duplicates [--context N] PATH ...")
		fmt.Fprintln(fs.Output(), "       tokensaver select --columns N -m TEXT ... PATH ...")
		fmt.Fprintln(fs.Output(), "       tokensaver select --values FILE#/KEY [vs FILE#/KEY] ...")
		fmt.Fprintln(fs.Output(), "       tokensaver select --capture RE [--capture RE ...] FILE|-")
		fs.PrintDefaults()
	}
	fs.StringVar(&c.Root, "root", ".", "project root")
	fs.IntVar(&c.Limits.Chars, "max-chars", 8000, "character limit including path and range labels")
	fs.IntVar(&c.Limits.Lines, "max-lines", 200, "line limit including labels")
	var columns int
	fs.Func("columns", "show excerpts with 1–1024 characters on each side of every literal hit", func(value string) error {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 1024 || columns != 0 {
			return errors.New("use --columns once with 1–1024 characters")
		}
		columns = n
		return nil
	})
	values := fs.Bool("values", false, "read 1–8 JSON, YAML, TOML or INI settings in order. Use vs between selectors to compare")
	duplicates := fs.Bool("duplicates", false, "select all repeated nonblank lines per file and diagnostic lines")
	var exclude string
	fs.Func("exclude", "skip whole lines matching a Go regexp, preserving diagnostic lines, ranges and literal windows", func(pattern string) error {
		if pattern == "" || exclude != "" {
			return errors.New("supply one nonempty --exclude expression")
		}
		exclude = pattern
		return nil
	})
	scope := fs.Bool("scope", false, "include enclosing functions, components or Git file changes for literal hits")
	radius := fs.Int("context", 0, "lines around each literal or duplicate-mode hit (0–20)")
	var matches, changes []string
	var captures []string
	fs.Func("capture", "capture fields from one unique whole line per Go regexp (repeat up to 8 times, use - for stdin)", func(s string) error {
		if s == "" || len(captures) == 8 {
			return errors.New("use 1–8 nonempty capture expressions")
		}
		captures = append(captures, s)
		return nil
	})
	fs.Func("change", "exact Git path to show in a saved patch, repeat for up to 8 files", func(path string) error {
		if len(changes) >= 8 || path == "" {
			return errors.New("expected 1–8 Git paths")
		}
		changes = append(changes, path)
		return nil
	})
	var selectors []server.CondenseFile
	addMatch := func(text string) error {
		if len(matches) == 8 || text == "" {
			return errors.New("specify 1–8 nonempty literal matches")
		}
		matches = append(matches, text)
		return nil
	}
	addRange := func(text string) error {
		for entry := range strings.SplitSeq(text, ",") {
			a, b, ok := strings.Cut(entry, "-")
			if !ok {
				b = a
			}
			first, err := strconv.Atoi(a)
			last, endErr := strconv.Atoi(b)
			if err != nil || endErr != nil || first < 1 || last < first {
				return errors.New("expected 1-based inclusive ranges such as 1-5,10,20-30")
			}
			if len(selectors) >= 16 {
				return errors.New("at most 16 selectors")
			}
			selectors = append(selectors, server.CondenseFile{StartLine: &first, EndLine: &last})
		}
		return nil
	}
	fs.Func("match", "literal text to find (repeatable)", addMatch)
	fs.Func("m", "alias for --match", addMatch)
	fs.Func("range", "one or more inclusive ranges (1-5,10,20-30)", addRange)
	fs.Func("r", "alias for --range", addRange)
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if c.Limits.Lines < 1 || c.Limits.Lines > 10000 || c.Limits.Chars < 1 || c.Limits.Chars > 262144 {
		return errors.New("invalid output limits")
	}
	if *values || len(captures) > 0 {
		mode := "values"
		if len(captures) > 0 {
			mode = "capture"
		}
		mixed := false
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case mode, "root", "max-chars", "max-lines":
			default:
				mixed = true
			}
		})
		if mode == "capture" && (mixed || fs.NArg() != 1) {
			return errors.New("--capture accepts a single file or - with only root and output limits")
		}
		if *values && (mixed || fs.NArg() < 1 || fs.NArg() > 12) {
			return errors.New("--values requires 1–8 file#/path selectors with only root and output limits")
		}
	}
	var hunk string
	if len(changes) > 0 {
		if *duplicates || *scope || columns != 0 || exclude != "" || len(matches) > 1 || len(selectors) > 0 || *radius != 0 || fs.NArg() != 1 {
			return errors.New("--change needs one saved patch and at most one optional --match for hunks")
		}
		if len(matches) > 0 {
			hunk = matches[0]
			matches = nil
		}
	}
	if columns > 0 && (*duplicates || *scope || exclude != "" || len(matches) == 0 || len(selectors) != 0 || *radius != 0) {
		return errors.New("--columns only accepts literal matches, paths and general options")
	}
	if *duplicates && (len(matches) != 0 || len(selectors) != 0 || exclude != "" || *scope) {
		return errors.New("--duplicates only accepts context, paths and general options")
	}
	if *radius < 0 || *radius > 20 {
		return errors.New("context must be between 0 and 20")
	}
	if (*scope && *radius != 0) || !*duplicates && len(matches) == 0 && (*scope || *radius != 0) {
		return errors.New("use --scope or --context 0–20 with a literal match")
	}
	for _, m := range matches {
		f := server.CondenseFile{Match: m}
		if !*scope {
			f.Context = radius
		}
		selectors = append(selectors, f)
	}
	if exclude != "" && len(selectors) == 0 {
		selectors = append(selectors, server.CondenseFile{})
	}
	if !*values && len(captures) == 0 && (!*duplicates && len(changes) == 0 && len(selectors) == 0 || fs.NArg() == 0 || fs.NArg() > 16/max(1, len(selectors))) {
		return errors.New("select requires paths and a selector (16 selectors total across all files)")
	}
	var files []server.CondenseFile
	for _, path := range fs.Args() {
		for _, f := range selectors {
			f.Path = path
			files = append(files, f)
		}
	}
	root, err := filepath.Abs(c.Root)
	if err != nil {
		return err
	}
	c.Root = root
	start := time.Now()
	e := analytics.Event{Tool: "select", Failed: true}
	if *values {
		e.Tool = "values"
	} else if len(captures) > 0 {
		e.Tool = "capture"
	} else if exclude != "" {
		e.Tool = "except"
	}
	defer func() {
		if e.Failed {
			e.Comparable = false
		}
		analytics.Record(root, e, start)
	}()
	ctx := analytics.WithEvent(context.Background(), &e)
	var result string
	if *values {
		result, err = c.SelectValues(ctx, fs.Args())
	} else if len(captures) > 0 {
		if fs.Arg(0) == "-" {
			if stdinIsTerminal() {
				return errors.New("use a pipe or redirected file for capture from stdin")
			}
			data, readErr := io.ReadAll(io.LimitReader(os.Stdin, 2<<20+1))
			if readErr != nil {
				return readErr
			}
			result, err = c.CaptureText(ctx, data, captures)
		} else {
			result, err = c.SelectCaptures(ctx, fs.Arg(0), captures)
		}
	} else if len(changes) > 0 {
		result, err = c.SelectChanges(ctx, fs.Arg(0), changes, hunk)
	} else if columns > 0 {
		result, err = c.SelectColumns(ctx, fs.Args(), matches, columns)
	} else if *duplicates {
		result, err = c.SelectDuplicates(ctx, fs.Args(), *radius)
	} else {
		result, err = c.SelectExcept(ctx, files, *scope, exclude)
	}
	if err != nil {
		return err
	}
	n, err := io.WriteString(os.Stdout, result)
	e.Returned = int64(n)
	e.Failed = err != nil
	return err
}
