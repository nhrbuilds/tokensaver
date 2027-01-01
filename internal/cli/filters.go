package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"tokensaver/internal/filters"
	"tokensaver/internal/rewrite"
)

// filtersCommand inspects the filter registry: list, show, test and explain.
// All of them print registry warnings and problems, because unlike the hook
// path these commands exist to surface them.
func filtersCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: tokensaver filters list | show NAME | test [NAME] | explain -- \"COMMAND\"")
	}
	reg := projectRegistryForFilters()
	printIssues(reg)
	sub, rest := args[0], args[1:]
	switch sub {
	case "list":
		return filtersList(reg)
	case "show":
		if len(rest) != 1 {
			return errors.New("usage: tokensaver filters show NAME")
		}
		return filtersShow(reg, rest[0])
	case "test":
		return filtersTest(reg, rest)
	case "explain":
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return errors.New("usage: tokensaver filters explain -- \"COMMAND\"")
		}
		return filtersExplain(reg, strings.Join(rest, " "))
	default:
		return usagef(fmt.Errorf("unknown filters command %q. Run tokensaver --help.", sub))
	}
}

func printIssues(reg *filters.Registry) {
	for _, w := range reg.Warnings() {
		fmt.Println("warning:", w)
	}
	for _, p := range reg.Problems() {
		fmt.Println("problem:", p)
	}
}

func filtersList(reg *filters.Registry) error {
	entries := reg.Entries()
	if len(entries) == 0 {
		fmt.Println("no filters loaded")
		return nil
	}
	for _, e := range entries {
		desc := e.Description
		if desc == "" {
			desc = "(no description)"
		}
		fmt.Printf("%-16s %-8s %s\n", e.Name, e.Source, desc)
	}
	return nil
}

func filtersShow(reg *filters.Registry, name string) error {
	e, ok := reg.Lookup(name)
	if !ok {
		return fmt.Errorf("no filter named %q", name)
	}
	f := e.Filter
	fmt.Println("name:", e.Name)
	fmt.Println("source:", e.Source)
	fmt.Println("description:", f.Description)
	fmt.Println("match_command:", f.MatchCommand)
	if f.ExcludeCommand != "" {
		fmt.Println("exclude_command:", f.ExcludeCommand)
	}
	if f.StripANSI {
		fmt.Println("strip_ansi: true")
	}
	for _, p := range f.StripLinesMatching {
		fmt.Println("strip_lines_matching:", p)
	}
	for _, p := range f.KeepLinesMatching {
		fmt.Println("keep_lines_matching:", p)
	}
	for _, r := range f.Replace {
		fmt.Println("replace:", r.Pattern, "->", r.Replacement)
	}
	for _, m := range f.MatchOutput {
		fmt.Println("match_output:", m.Pattern, "->", m.Message)
	}
	if f.TruncateLinesAt > 0 {
		fmt.Println("truncate_lines_at:", f.TruncateLinesAt)
	}
	if f.HeadLines > 0 {
		fmt.Println("head_lines:", f.HeadLines)
	}
	if f.TailLines > 0 {
		fmt.Println("tail_lines:", f.TailLines)
	}
	if f.MaxLines > 0 {
		fmt.Println("max_lines:", f.MaxLines)
	}
	if f.OnEmpty != "" {
		fmt.Println("on_empty:", f.OnEmpty)
	}
	tests := 0
	for _, t := range reg.Tests() {
		if t.Filter == e.Name {
			tests++
		}
	}
	fmt.Println("inline tests:", tests)
	return nil
}

func filtersTest(reg *filters.Registry, args []string) error {
	fs := flag.NewFlagSet("tokensaver filters test", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), "Usage: tokensaver filters test [NAME]") }
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	name := ""
	if fs.NArg() > 0 {
		name = fs.Arg(0)
		if fs.NArg() > 1 {
			return errors.New("usage: tokensaver filters test [NAME]")
		}
	}
	passed, failures := reg.RunTests(name)
	if passed > 0 {
		fmt.Println("passed", passed)
	}
	for _, f := range failures {
		fmt.Printf("FAIL %s [%s]: %s\n", f.Filter, f.Test, f.Reason)
	}
	if len(failures) > 0 {
		return &ExitError{Code: 1}
	}
	if passed == 0 {
		fmt.Println("no inline tests found")
	}
	return nil
}

func filtersExplain(reg *filters.Registry, command string) error {
	fmt.Println("command:", command)
	statements, ok := rewrite.Statements(command)
	if !ok {
		fmt.Println("the command does not parse; nothing is rewritten")
		return nil
	}
	if len(statements) == 0 {
		fmt.Println("no simple command found; nothing is rewritten")
		return nil
	}
	for i, words := range statements {
		argv, at := filters.Effective(words)
		fmt.Printf("command %d: effective words: %v\n", i+1, argv)
		d := reg.Decide(argv)
		fmt.Printf("  decision: %s\n", d.Reason)
		if d.Filter != nil {
			fmt.Printf("  filter: %s (from %s)\n", d.Filter.Name, d.Filter.Source)
		}
		if at > 0 {
			fmt.Printf("  skipped before the command: %v\n", words[:at])
		}
	}
	rewritten, ok := rewrite.Command(reg, command)
	if ok {
		fmt.Println("rewritten:", rewritten)
	} else {
		fmt.Println("rewritten: (unchanged)")
	}
	return nil
}

// trustCommand grants, lists or revokes trust for a project filter file.
func trustCommand(args []string) error {
	fs := flag.NewFlagSet("tokensaver trust", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: tokensaver trust [DIR] | trust --list | trust --revoke [DIR]")
		fs.PrintDefaults()
	}
	list := fs.Bool("list", false, "list granted project directories")
	revoke := fs.Bool("revoke", false, "revoke trust for a directory")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	dir, err := trustTarget(fs.Args())
	if err != nil {
		return err
	}
	trustDir, err := filters.DefaultTrustDir()
	if err != nil {
		return err
	}
	trust := filters.Trust{Dir: trustDir}
	switch {
	case *list:
		records, err := trust.List()
		if err != nil {
			return err
		}
		if len(records) == 0 {
			fmt.Println("no trusted project directories")
			return nil
		}
		for _, r := range records {
			fmt.Printf("%s  %s  %s\n", r.Dir, r.Hash[:12], r.Created.Format("2006-01-02 15:04"))
		}
		return nil
	case *revoke:
		if err := trust.Revoke(dir); err != nil {
			return err
		}
		fmt.Println("revoked trust for", dir)
		return nil
	}
	data, err := filters.ProjectFilters(dir)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no %s in %s", filters.ProjectFile, dir)
	}
	if err != nil {
		return err
	}
	if trust.Granted(dir, data) {
		fmt.Println("already trusted:", dir)
		return nil
	}
	if _, err := trust.Grant(dir, data); err != nil {
		return err
	}
	fmt.Println("granted trust for", dir)
	fmt.Println("the project filters in", filters.ProjectFile, "are now active in that directory")
	return nil
}

func trustTarget(args []string) (string, error) {
	switch len(args) {
	case 0:
		return os.Getwd()
	case 1:
		return args[0], nil
	default:
		return "", errors.New("usage: tokensaver trust [DIR]")
	}
}
