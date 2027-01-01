package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
	"unicode/utf8"

	"tokensaver/internal/analytics"
	"tokensaver/internal/analyze"
	"tokensaver/internal/condense"
)

func packCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver pack", flag.ContinueOnError)
	var keep []string
	f.Func("keep", "leave matching rows visible in full (repeat up to 8 literals)", func(term string) error {
		if term == "" || len(keep) == 8 {
			return errors.New("specify 1–8 nonempty literals")
		}
		keep = append(keep, term)
		return nil
	})
	radius := f.Int("context", 0, "also leave 0–20 rows around each --keep hit visible")
	expand := f.Bool("expand", false, "restore and check a packed stream, passing unmarked input through")
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver pack [--keep TEXT ... [--context N] | --expand] < input\nGroup exact repeated rows for human inspection. UTF-8, up to 8 MiB. No cache.")
		f.PrintDefaults()
	}
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("pack takes input from stdin only")
	}
	if *expand && f.NFlag() != 1 || len(keep) == 0 && !*expand && f.NFlag() != 0 {
		return errors.New("use --expand alone or --keep with a nonempty literal")
	}
	start := time.Now()
	e := analytics.Event{Tool: "pack", Failed: true}
	if *expand {
		e.Tool = "expand"
	}
	defer func() {
		if root, err := os.Getwd(); err == nil {
			analytics.Record(root, e, start)
		}
	}()
	in, err := io.ReadAll(io.LimitReader(os.Stdin, condense.LosslessCeiling+1))
	if err != nil {
		return err
	}
	if len(in) > condense.LosslessCeiling {
		return condense.ErrLosslessCeiling
	}
	if !utf8.Valid(in) || bytes.IndexByte(in, 0) >= 0 {
		return errors.New("pack requires UTF-8 text without NUL bytes")
	}
	var text string
	if *expand {
		text, err = analyze.UnpackText(string(in))
	} else {
		text, err = analyze.PackKeeping(string(in), keep, *radius)
	}
	if err != nil {
		return err
	}
	n, err := io.WriteString(os.Stdout, text)
	e.Failed = err != nil
	e.Original = int64(len(in))
	e.Returned = int64(n)
	e.Comparable = !*expand && err == nil
	return err
}
