package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"tokensaver/internal/analyze"
	"tokensaver/internal/recall"
)

// recallCommand prints or manages stored raw output. Flags may appear before
// or after the id, so the id is separated before flag parsing.
func recallCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver recall", flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver recall ID [--head N] [--tail N] [--grep REGEX [--header REGEX]] [--max-chars N]")
		fmt.Fprintln(f.Output(), "       tokensaver recall ID --paths-after N")
		fmt.Fprintln(f.Output(), "       tokensaver recall --list | --clear")
		f.PrintDefaults()
	}
	head := f.Int("head", 0, "print only the first N lines")
	tail := f.Int("tail", 0, "after --head, print only the last N lines")
	grep := f.String("grep", "", "print only lines matching this regular expression")
	header := f.String("header", "", "with --grep, keep the preceding matching header for each group")
	maxChars := f.Int("max-chars", 0, "limit the output length in bytes")
	pathsAfter := f.Int("paths-after", 0, "return remaining grouped paths after N paths already shown")
	list := f.Bool("list", false, "list stored entries")
	clear := f.Bool("clear", false, "remove every entry")
	flagArgs, ids := splitRecallArgs(args)
	if err := parseFlags(f, flagArgs); err != nil {
		return err
	}
	var paths bool
	f.Visit(func(opt *flag.Flag) {
		if opt.Name == "paths-after" {
			paths = true
		}
	})
	if paths && (*pathsAfter < 0 || f.NFlag() != 1 || len(ids) != 1) {
		return errors.New("use --paths-after with a recall ID, a nonnegative count and no other options")
	}
	if *header != "" && (*grep == "" || *list || *clear || *head != 0 || *tail != 0 || *maxChars != 0) {
		return errors.New("--header requires --grep and cannot be combined with truncation, --list or --clear")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	store := recall.Store{Dir: filepath.Join(home, ".tokensaver", "recall")}
	if *clear {
		if len(ids) != 0 {
			return errors.New("see recall --help")
		}
		n, err := store.Clear()
		if err == nil {
			fmt.Printf("removed %d entries\n", n)
		}
		return err
	}
	if *list {
		if len(ids) != 0 {
			return errors.New("see recall --help")
		}
		return listRecall(store)
	}
	if len(ids) != 1 {
		return errors.New("usage: tokensaver recall ID [--head N] [--tail N] [--grep REGEX [--header REGEX]] [--max-chars N]")
	}
	_, data, err := store.Load(ids[0])
	if err != nil {
		return err
	}
	if paths {
		out, err := analyze.RemainingPaths(data, *pathsAfter)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(out)
		return err
	}
	var matcher *regexp.Regexp
	if *grep != "" {
		if matcher, err = regexp.Compile(*grep); err != nil {
			return err
		}
	}
	if *header != "" {
		pattern, err := regexp.Compile(*header)
		if err != nil {
			return err
		}
		out, err := selectWithHeaders(data, pattern, matcher)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(out)
		return err
	}
	out := selectLines(data, *head, *tail, matcher)
	if *maxChars > 0 && len(out) > *maxChars {
		// Cut at a rune boundary so the terminal never receives a broken
		// UTF-8 sequence from a multi-byte character at the limit.
		out = out[:*maxChars]
		for len(out) > 0 && !utf8.Valid(out) {
			out = out[:len(out)-1]
		}
	}
	_, err = os.Stdout.Write(out)
	return err
}

// splitRecallArgs separates flags from positional ids regardless of order.
// A flag that consumes a value takes the next argument with it.
func splitRecallArgs(args []string) (flagArgs, ids []string) {
	takesValue := map[string]bool{"--head": true, "--tail": true, "--grep": true, "--header": true, "--max-chars": true, "--paths-after": true}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			ids = append(ids, a)
			continue
		}
		flagArgs = append(flagArgs, a)
		if takesValue[a] && i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}
	return flagArgs, ids
}

// selectLines narrows stored output without ever changing a kept line.
func selectLines(data []byte, head, tail int, matcher *regexp.Regexp) []byte {
	if head <= 0 && tail <= 0 && matcher == nil {
		return data
	}
	text := string(data)
	hadFinal := strings.HasSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	if hadFinal {
		// The last element after a final newline is a split artifact.
		lines = lines[:len(lines)-1]
	}
	if matcher != nil {
		kept := lines[:0]
		for _, line := range lines {
			if matcher.MatchString(line) {
				kept = append(kept, line)
			}
		}
		lines = kept
	}
	if head > 0 && head < len(lines) {
		lines = lines[:head]
	}
	if tail > 0 && tail < len(lines) {
		lines = lines[len(lines)-tail:]
	}
	if len(lines) == 0 {
		return nil
	}
	out := strings.Join(lines, "\n")
	if hadFinal {
		out += "\n"
	}
	return []byte(out)
}

func listRecall(store recall.Store) error {
	entries, err := store.List()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Println("no stored output")
		return nil
	}
	for _, e := range entries {
		command := ""
		if len(e.Command) > 0 {
			command = strings.Join(e.Command, " ")
		}
		fmt.Printf("%s  %s  exit %-3d  %d B  %s\n",
			e.ID, e.Created.Format(time.DateTime), e.Exit, e.Original, command)
	}
	return nil
}

// Each header owns the following lines up to the next header. Delay output
// until a match and refuse to guess a group for an unanchored match.
func selectWithHeaders(data []byte, header, match *regexp.Regexp) ([]byte, error) {
	var out bytes.Buffer
	var current []byte
	printed := false
	for line := range bytes.Lines(data) {
		body := bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		isHeader := header.Match(body)
		if isHeader {
			current, printed = line, false
		}
		if !match.Match(body) {
			continue
		}
		if current == nil {
			return nil, errors.New("a match precedes the first --header, check the header pattern")
		}
		if !printed {
			out.Write(current)
			printed = true
		}
		if !isHeader {
			out.Write(line)
		}
	}
	if out.Len() == 0 {
		return nil, errors.New("no matching records")
	}
	return out.Bytes(), nil
}
