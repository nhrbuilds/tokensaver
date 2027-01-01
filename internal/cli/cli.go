package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
	"tokensaver/internal/recall"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
	"tokensaver/internal/version"
)

// fits reports whether text respects the character and line limits.
func fits(text string, l condense.Limits) bool {
	if utf8.RuneCountInString(text) > l.Chars {
		return false
	}
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1 <= l.Lines
}

// Run executes a tokensaver command without the executable name.
func Run(args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return usage(os.Stdout)
	}
	action := "serve"
	if len(args) == 0 {
		action = "start"
	}
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		action, args = args[0], args[1:]
	}
	if action == "help" {
		return usage(os.Stdout)
	}
	if action == "patch" {
		return patchCommand(args)
	}
	if action == "pack" {
		return packCommand(args)
	}
	if action == "select" {
		return selectCLI(args)
	}
	if action == "ask" {
		return askCommand(args)
	}
	if action == "brief" {
		return briefCommand(args)
	}
	if action == "analytics" {
		return analyticsCLI(args)
	}
	if action == "recheck" {
		return recheckCommand(args)
	}
	if action == "run" {
		return runCommand(args, false)
	}
	if action == "bypass" {
		return runCommand(args, true)
	}
	if action == "recall" {
		return recallCommand(args)
	}
	if action == "rewrite" {
		return rewriteCommand(args)
	}
	if action == "hook" {
		return hookCommand(args)
	}
	if action == "init" {
		return initCommand(args)
	}
	if action == "filters" {
		return filtersCommand(args)
	}
	if action == "trust" {
		return trustCommand(args)
	}
	if action == "proxy" {
		return proxyCommand(args)
	}
	if action == "launch" {
		return launchCommand(args)
	}
	if action == "delegate" {
		return delegateCommand(args)
	}
	if action == "rules" {
		return rulesCommand(args)
	}
	if action == "tray" {
		return trayCommand(args)
	}
	if action == "projects" {
		return projectsCommand(args)
	}
	if action == "bridge" {
		return bridgeCommand(args)
	}
	if action == "config" {
		return configCommand(args)
	}
	if action == "cache" {
		if len(args) == 0 || !genericActions["cache "+args[0]] {
			return usagef(errors.New("cache needs stats or clear. Run tokensaver --help."))
		}
		action, args = "cache "+args[0], args[1:]
	}
	if action == "symbols" || action == "snapshot" || action == "refs" || action == "locate" || action == "json" {
		return inspectCLI(action, args)
	}
	if action == "version" {
		if len(args) != 0 {
			return usagef(fmt.Errorf("version takes no arguments, got %q", args[0]))
		}
		fmt.Println("tokensaver", version.Version)
		return nil
	}
	if !genericActions[action] {
		return usagef(fmt.Errorf("unknown command %q. Run tokensaver --help.", action))
	}
	var c server.Config
	var err error
	var port int
	var trayProbe, httpProbe bool
	flags := flag.NewFlagSet("tokensaver "+action, flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: tokensaver %s [flags]\n", action)
		if action == "read" {
			fmt.Fprintln(os.Stderr, "tokensaver read [flags] PATH [PATH ...]")
		}
		flags.PrintDefaults()
	}
	if action == "doctor" {
		flags.IntVar(&port, "port", registry.DefaultPort, "loopback port for the MCP probe")
		flags.BoolVar(&trayProbe, "tray", false, "require authenticated tray access for --root")
		flags.BoolVar(&httpProbe, "http", false, "require a standalone start endpoint for --root")
	}
	if action == "start" {
		flags.IntVar(&port, "port", registry.DefaultPort, "loopback HTTP port")
		flags.BoolVar(&c.BatchOnly, "batch-only", false, "expose reads and batch, without cache or shell")
		c.NoCache = true
	}
	if action == "read" || action == "filter" {
		flags.BoolVar(&c.Adaptive, "adaptive", false, "keep full text when possible, otherwise group or extract diagnostics for logs")
		flags.BoolVar(&c.Diagnostics, "diagnostics", false, "show numbered diagnostic excerpts")
		flags.IntVar(&c.Radius, "context", 2, "surrounding lines (0-20, default 2 for diagnostics and 0 for --match)")
		flags.BoolVar(&c.Compact, "compact", false, "group consecutive numbered Go test progress lines")
		flags.BoolVar(&c.Quiet, "quiet", false, "omit byte metrics from stderr")
	}
	var match string
	var since *string
	var first, last *int
	if action == "read" || action == "filter" {
		help := "delta or a previous delta tag (stores line hashes)"
		if action == "read" {
			help += "; view or a previous view tag for a disk-free recheck"
		}
		flags.Func("since", help, func(value string) error {
			_, delta := inspect.DeltaBase(value)
			c.InspectTools = delta
			if !delta && (action != "read" || value != "view" && !strings.HasPrefix(value, "view:")) {
				return errors.New("invalid --since value (see --help)")
			}
			since = &value
			return nil
		})
		flags.DurationVar(&c.Store.TTL, "cache-ttl", 5*time.Minute, "delta index lifetime")
		flags.StringVar(&c.Store.Dir, "cache-dir", "", "private delta index directory (default ~/.tokensaver/cache)")
	}
	if action == "read" {
		first = flags.Int("start-line", 0, "first source line (1-based, requires --end-line)")
		last = flags.Int("end-line", 0, "last source line (inclusive, requires --start-line)")
		flags.StringVar(&match, "match", "", "case-sensitive literal to find in each file")
	} else if action == "serve" || action == "doctor" {
		flags.BoolVar(&c.Focus, "focus", false, "expose brief, read, locate and select only, without cache or shell")
		flags.BoolVar(&c.InspectTools, "inspect", false, "enable the batch, brief, log, symbols, refs, locate, related, json and snapshot ops of the condense tool")
		flags.BoolVar(&c.BatchOnly, "batch-only", false, "expose reads and batch only, without cache or shell")
	}
	flags.StringVar(&c.Root, "root", ".", "project root for reads, commands and analytics")
	flags.IntVar(&c.Limits.Chars, "max-chars", 8000, "maximum output characters (1-262144)")
	flags.IntVar(&c.Limits.Lines, "max-lines", 200, "maximum output lines (1-10000)")
	flags.BoolVar(&c.Limits.Strip, "strip-noise", false, "strip ANSI CSI, trailing spaces and repeated blank lines")
	if action != "read" && action != "filter" && action != "start" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		flags.BoolVar(&c.Shell, "allow-shell", false, "expose arbitrary command execution")
		flags.DurationVar(&c.Timeout, "timeout", 30*time.Second, "default command timeout; the shell op may set its own, capped at 10 minutes")
		flags.BoolVar(&c.NoCache, "no-cache", false, "hide cached tools")
		flags.DurationVar(&c.Store.TTL, "cache-ttl", 5*time.Minute, "cache validity duration")
		flags.StringVar(&c.Store.Dir, "cache-dir", filepath.Join(home, ".tokensaver", "cache"), "private cache directory")
	}
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if since != nil && c.InspectTools {
		if c.Store.TTL <= 0 || c.Adaptive || c.Compact || c.Diagnostics || c.Limits.Strip {
			return errors.New("delta requires a positive cache TTL and an exact result")
		}
		if c.Store.Dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			c.Store.Dir = filepath.Join(home, ".tokensaver", "cache")
		}
		if action == "filter" {
			c.Root, err = filepath.Abs(c.Root)
			if err != nil {
				return err
			}
		}
	}
	if action != "read" && flags.NArg() != 0 {
		return usagef(fmt.Errorf("unexpected argument %q for tokensaver %s", flags.Arg(0), action))
	}
	if c.Limits.Chars < 1 || c.Limits.Chars > 262144 || c.Limits.Lines < 1 || c.Limits.Lines > 10000 || (action != "read" && action != "filter" && action != "start" && (c.Timeout <= 0 || c.Store.TTL <= 0)) {
		return errors.New("invalid limits or durations (see --help)")
	}
	if c.Radius < 0 || c.Radius > 20 {
		return errors.New("context must be 0 to 20")
	}
	if (c.Adaptive || c.Diagnostics) && (c.Compact || c.Limits.Strip || match != "" || c.Adaptive && c.Diagnostics) {
		return errors.New("select only one of --adaptive or --diagnostics, without --compact, --strip-noise or --match")
	}
	if (c.Compact || c.Adaptive || c.Diagnostics) && (action == "serve" || action == "start" || action == "doctor") {
		return errors.New("--compact, --adaptive and --diagnostics are read/filter flags; serve with only --inspect for lossless reads")
	}
	if c.Focus {
		if c.InspectTools || c.BatchOnly || c.Shell || c.Limits.Strip {
			return errors.New("--focus cannot be combined with --inspect, --batch-only, --allow-shell or --strip-noise")
		}
		c.NoCache = true
	}
	if c.InspectTools && c.BatchOnly {
		return errors.New("--batch-only cannot be combined with --inspect")
	}
	switch action {
	case "filter":
		start := time.Now()
		e := analytics.Event{Tool: "filter", Failed: true}
		defer func() { analytics.Record(c.Root, e, start) }()
		w := c.Writer(c.Limits, true)
		if _, err := io.Copy(w, os.Stdin); err != nil {
			return err
		}
		text, finishErr := w.FinishChecked()
		if finishErr != nil {
			return finishErr
		}
		// The default filter is lossless: it strips ANSI only and never drops
		// a line. Only an explicit --adaptive, --diagnostics or --compact
		// request runs the heuristic path, which bounds itself.
		if w.Overflowed() {
			return condense.ErrLosslessCeiling
		}
		if !c.Compact && !c.Adaptive && !c.Diagnostics && !fits(text, c.Limits) {
			return errors.New("input exceeds the output budget; raise --max-chars and --max-lines or request --adaptive, --diagnostics or --compact")
		}
		if since != nil {
			text, err = c.FilterDelta(text, *since)
			if err != nil {
				return err
			}
		}
		if !c.Quiet {
			log.Printf("tool=filter original_bytes=%d returned_bytes=%d", w.Original, len(text))
		}
		_, err = io.WriteString(os.Stdout, text)
		e.Failed = err != nil
		e.Comparable = !e.Failed
		e.Original = w.Original
		e.Returned = int64(len(text))
		return err
	case "cache stats", "cache clear":
		count, size, err := c.Store.Scan(action == "cache clear")
		if err != nil {
			return err
		}
		fmt.Printf("%s entries=%d bytes=%d directory=%s\n", action, count, size, c.Store.Dir)
		return nil
	case "doctor", "serve", "read", "start":
		c.Root, err = filepath.Abs(c.Root)
		if err != nil {
			return err
		}
		if c.Shell && (action == "serve" || action == "doctor") {
			// The shell tool condenses with the same filter registry the run
			// command uses, and stores cut output for recall.
			c.Filters = registryAt(c.Root)
			if home, err := os.UserHomeDir(); err == nil {
				c.Recall = recall.Store{Dir: filepath.Join(home, ".tokensaver", "recall")}
			}
		}
		root, err := os.OpenRoot(c.Root)
		if err != nil {
			return err
		}
		root.Close()
		if action == "read" {
			var input server.BatchInput
			ranged := false
			var matchContext *int
			flags.Visit(func(f *flag.Flag) {
				if f.Name == "context" && match != "" {
					matchContext = &c.Radius
				}
				if f.Name == "start-line" || f.Name == "end-line" {
					ranged = true
				}
			})
			if !ranged {
				first, last = nil, nil
			} else if *first < 1 || *last < *first || match != "" || c.Adaptive || c.Diagnostics || c.Compact || c.Limits.Strip {
				return errors.New("require 1 <= start-line <= end-line without other read modes")
			}
			if since != nil && flags.NArg() != 1 {
				if !c.InspectTools {
					return errors.New("--since view requires exactly one path")
				}
				input.Since = *since
				since = nil
			}
			for _, path := range flags.Args() {
				input.Files = append(input.Files, server.ReadInput{Since: since, Path: path, Match: match, Context: matchContext, StartLine: first, EndLine: last})
			}
			start := time.Now()
			e := analytics.Event{Tool: "read", Failed: true}
			defer func() {
				if e.Failed {
					e.Comparable = false
				}
				analytics.Record(c.Root, e, start)
			}()
			ctx := analytics.WithEvent(context.Background(), &e)
			result, _, err := c.Batch(ctx, input)
			if err != nil {
				return err
			}
			n, err := io.WriteString(os.Stdout, result.Content[0].(*mcp.TextContent).Text)
			e.Returned = int64(n)
			if err != nil {
				return err
			}
			if result.IsError {
				return errors.New("read failed")
			}
			e.Failed = false
			return nil
		}
		if c.BatchOnly {
			if c.Shell {
				return errors.New("--batch-only cannot be combined with --allow-shell")
			}
			c.NoCache = true
		}
		if action == "doctor" {
			if trayProbe && httpProbe {
				return errors.New("choose --tray or --http")
			}
			var serveArgs []string
			flags.Visit(func(f *flag.Flag) {
				switch f.Name {
				case "tray", "http", "port":
					return
				}
				serveArgs = append(serveArgs, "--"+f.Name+"="+f.Value.String())
			})
			return doctor(c, serveArgs, port, trayProbe, httpProbe)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if action == "start" {
			c.InspectTools = !c.BatchOnly
			return server.Start(ctx, c, port, func(e registry.Endpoint) {
				log.Printf("Keep this terminal open. In another terminal in the same directory, run tokensaver config AGENT --port %d --root %q. Keep generated credentials private.", port, e.Root)
				for _, a := range agents {
					log.Printf("  %-15s %s", a, destinations[a])
				}
				log.Print("Merge the snippet, reconnect, then check the tokensaver tool list. Use config all --help for export options.")
			})
		}
		warnBroadRoot(c.Root)
		s := c.Server()
		stopReporting := server.WatchStdio(s)
		defer stopReporting()
		return s.Run(ctx, &server.StdioTransport{Drain: server.DrainFor(c.Timeout)})
	default:
		return usagef(fmt.Errorf("unknown command %q. Run tokensaver --help.", action))
	}
}
