package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/server"
)

func inspectCLI(action string, args []string) error {
	var c server.Config
	var locate server.LocateArgs
	var snap server.SnapshotArgs
	var sym server.SymbolArgs
	var cacheIndex bool
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.StringVar(&c.Root, "root", ".", "source root")
	flags.IntVar(&c.Limits.Chars, "max-chars", 8000, "complete output character limit")
	flags.IntVar(&c.Limits.Lines, "max-lines", 200, "complete output line limit")
	home, _ := os.UserHomeDir()
	def := ""
	if home != "" {
		def = filepath.Join(home, ".tokensaver", "cache")
	}
	if action != "locate" {
		flags.StringVar(&c.Store.Dir, "cache-dir", def, "private cache directory")
		flags.DurationVar(&c.Store.TTL, "cache-ttl", 5*time.Minute, "cache validity duration")
	}
	if action == "locate" {
		flags.Usage = func() {
			fmt.Fprintln(flags.Output(), "Usage: tokensaver locate [--include-deps] [--summary | --counts | --columns N] [--lang LANGUAGE] [--path DIR] TEXT [TEXT ...]")
			fmt.Fprintln(flags.Output(), "Search indexed source for 1–8 case-sensitive literals. Default output lists matching lines by file.")
			flags.PrintDefaults()
		}
		flags.StringVar(&locate.Language, "lang", "", "indexed language or framework")
		flags.StringVar(&locate.Path, "path", "", "visible subdirectory relative to root")
		flags.BoolVar(&locate.IncludeDeps, "include-deps", false, "also search vendor, node_modules, target, obj and dist")
		flags.BoolVar(&locate.Summary, "summary", false, "give totals per term and, for multiple terms, files containing all of them")
		flags.BoolVar(&locate.Counts, "counts", false, "only give matching line counts by file")
		flags.Func("columns", "show excerpts with 1–1024 surrounding characters per hit", func(v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1024 || locate.Columns != 0 {
				return errors.New("use --columns once with 1–1024 characters")
			}
			locate.Columns = n
			return nil
		})
	} else if action == "json" {
		flags.Usage = func() {
			fmt.Fprintln(flags.Output(), "Usage: tokensaver json [flags] FILE /POINTER [/POINTER ...]")
			fmt.Fprintln(flags.Output(), "One pointer returns its exact value. Two to eight return an array in request order.")
			flags.PrintDefaults()
		}
	} else if action == "snapshot" {
		flags.StringVar(&snap.Since, "since", "", "revision of the prior file contents")
	} else {
		sym.References = action == "refs"
		flags.StringVar(&sym.Language, "lang", "", "language or framework filter (default all)")
		if sym.References {
			flags.BoolVar(&sym.Source, "source", false, "include enclosing functions or nearby lines around each literal hit")
		} else {
			flags.BoolVar(&sym.Source, "source", false, "include entire declarations for the supplied name")
		}
		flags.BoolVar(&cacheIndex, "cache-index", false, "store declaration names and offsets on disk")
	}
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if c.Limits.Chars < 1 || c.Limits.Chars > 262144 || c.Limits.Lines < 1 || c.Limits.Lines > 10000 || action != "locate" && c.Store.TTL <= 0 {
		return errors.New("invalid limits or cache duration")
	}
	if (action == "snapshot" || cacheIndex) && c.Store.Dir == "" {
		return errors.New("set --cache-dir to a private directory")
	}
	var err error
	c.Root, err = filepath.Abs(c.Root)
	if err != nil {
		return err
	}
	var result string
	start := time.Now()
	e := analytics.Event{Tool: action, Failed: true}
	ctx := analytics.WithEvent(context.Background(), &e)
	defer func() {
		if e.Failed {
			e.Comparable = false
		}
		analytics.Record(c.Root, e, start)
	}()
	if action == "locate" {
		locate.Terms = flags.Args()
		result, err = c.Locate(ctx, locate)
	} else if action == "snapshot" {
		if flags.NArg() != 1 {
			return errors.New("usage: tokensaver snapshot [--since REVISION] FILE")
		}
		snap.Path = flags.Arg(0)
		result, err = c.Snapshot(ctx, snap)
	} else if action == "json" {
		if flags.NArg() < 2 {
			return errors.New("usage: tokensaver json [flags] FILE /POINTER [/POINTER ...]")
		}
		result, err = c.JSON(ctx, flags.Arg(0), flags.Args()[1:]...)
	} else {
		if sym.References && flags.NArg() != 1 {
			return errors.New("usage: tokensaver refs [--source] [--lang LANGUAGE] LITERAL")
		}
		if flags.NArg() > 1 {
			return errors.New("usage: tokensaver symbols [--source] [NAME]")
		}
		sym.Name = flags.Arg(0)
		result, err = c.Symbols(ctx, sym, cacheIndex)
	}
	if err != nil {
		return err
	}
	n, err := fmt.Println(result)
	e.Returned = int64(n)
	e.Failed = err != nil
	return err
}
