package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/inspect"
	"tokensaver/internal/presence"
	"tokensaver/internal/recall"
	"tokensaver/internal/run"
)

// ExitError carries a child's exit code to the process boundary without a
// printed message. main exits with the code and stays silent.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// recheckCommand opts into a caller-held tag. No token or command from
// previous runs is looked up to decide what to execute.
func recheckCommand(args []string) error {
	fs := flag.NewFlagSet("tokensaver recheck", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: tokensaver recheck [--since check|delta|lines|TAG] -- COMMAND [ARG...]")
		fmt.Fprintln(fs.Output(), "Runs COMMAND once. Keep the tag and result. Reuse only on exit 0 with a verified result or unchanged marker.")
		fmt.Fprintln(fs.Output(), "Delta and lines store line hashes and require a client that can apply verified edits.")
		fmt.Fprintln(fs.Output(), "Lines bypasses filters and analyzers and resends volatile rows unredacted. CLI only.")
		fs.PrintDefaults()
	}
	var check run.CheckRequest
	fs.StringVar(&check.Since, "since", "check", "check, delta, lines or the previous tag for that mode")
	fs.DurationVar(&check.Store.TTL, "cache-ttl", 5*time.Minute, "line index lifetime")
	fs.StringVar(&check.Store.Dir, "cache-dir", "", "private line index directory (default ~/.tokensaver/cache)")
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("recheck requires a command")
	}
	_, check.RawLines = inspect.LineBase(check.Since)
	if _, delta := inspect.DeltaBase(check.Since); (delta || check.RawLines) && check.Store.Dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		check.Store.Dir = filepath.Join(home, ".tokensaver", "cache")
	}
	if err := check.Validate(); err != nil {
		return err
	}
	return executeCommand(fs.Args(), false, check, "")
}

// Only hook rewrites prepend a marker. Leave all child arguments intact.
func runCommand(args []string, bypass bool) error {
	var agent string
	if !bypass {
		var err error
		agent, args, err = markedCommand(args)
		if err != nil {
			return err
		}
	}
	return executeCommand(args, bypass, run.CheckRequest{}, agent)
}

func executeCommand(args []string, bypass bool, check run.CheckRequest, agent string) error {
	if len(args) == 0 {
		if bypass {
			return errors.New("usage: tokensaver bypass COMMAND [ARG...] (every argument belongs to the command)")
		}
		return errors.New("usage: tokensaver run COMMAND [ARG...] (every argument belongs to the command)")
	}
	// The working directory and HOME feed analytics and recall, both
	// best-effort features: a sandbox without them must still run the
	// command. Their failures never gate execution.
	root, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	registry := projectRegistryForFilters()
	// Registry problems never stop the command; only verbose runs see them.
	if os.Getenv("TOKENSAVER_VERBOSE") == "1" {
		for _, w := range registry.Warnings() {
			fmt.Fprintln(os.Stderr, w)
		}
		for _, p := range registry.Problems() {
			fmt.Fprintln(os.Stderr, p)
		}
	}
	tool := "run"
	mode := os.Getenv("TOKENSAVER_RUN")
	options := run.Options{
		Registry:   registry,
		Check:      check,
		GroupPaths: !bypass && mode == "paths",
		Pack:       !bypass && (mode == "pack" || mode == "templates"),
		Templates:  !bypass && mode == "templates",
	}
	if home != "" {
		options.Store = recall.Store{Dir: filepath.Join(home, ".tokensaver", "recall")}
	}
	if bypass {
		tool = "bypass"
		options.Pass = true
	}
	s, err := run.Command(context.Background(), args, options)
	if err != nil {
		return err
	}
	if analytics.Enabled() && root != "" && home != "" {
		start := time.Now().Add(-time.Duration(s.Micros) * time.Microsecond)
		kind := ""
		if s.Failed {
			kind = analytics.KindCommand
		}
		event := analytics.Event{
			Kind:       kind,
			Tool:       tool,
			Original:   s.Original,
			Returned:   s.Returned,
			Comparable: s.Comparable,
			Filter:     s.Filter,
			Failed:     s.Failed,
		}
		if agent != "" {
			event.Source = "hook"
			event.Agent = presence.Label(agent)
		}
		analytics.Record(root, event, start)
	}
	if s.Exit == 0 {
		return nil
	}
	return &ExitError{Code: s.Exit}
}
