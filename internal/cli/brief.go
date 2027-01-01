package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/server"
)

func briefCommand(args []string) error {
	var c server.Config
	var a server.BriefInput
	f := flag.NewFlagSet("tokensaver brief", flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver brief [flags] [PATH ...]\nPrint a local prompt for review. No model call, server or result cache.")
		f.PrintDefaults()
	}
	f.StringVar(&c.Root, "root", ".", "project root")
	f.IntVar(&c.Limits.Chars, "max-chars", 12000, "prompt character budget (1-262144, 12000 per name up to 48000, 48000 for helpers)")
	f.IntVar(&c.Limits.Lines, "max-lines", 300, "prompt line budget (1-10000, 300 per name up to 1200, 1200 for helpers)")
	agent := f.String("agent", "", "prompt guidance for --auto (codex, claude, kiro or opencode)")
	auto := f.Bool("auto", false, "select task-named files or look up 1–8 code identifiers")
	related := f.String("related", "", "find a function and possible helpers by name")
	depth := f.Int("depth", 3, "levels of possible helpers for --related (0–6)")
	lang := f.String("lang", "", "language or framework for --related")
	f.BoolVar(&c.TraceInputs, "trace-inputs", false, "experimental evidence for input-specific comparisons with --auto; verify actual results")
	f.BoolVar(&c.FollowLocations, "follow-locations", false, "include local source locations from trusted logs with --auto")
	check := f.Int("check-answers", 0, "validate a JSON reply from stdin for 1–8 answers and print it only if complete (standalone)")
	answerJSON := f.Bool("answers-json", false, "request an ordered JSON array of answer strings or null for missing evidence (with --auto)")
	fromStdin := f.Bool("tasks-stdin", false, "read 1–8 questions from stdin, one per line, instead of --task (with --auto)")
	oneLine := f.Bool("one-line", false, "request exactly one numbered answer line per question (multiple --auto tasks)")
	var tasks []string
	f.Func("task", "question to append after evidence (repeat up to 8 times with --auto)", func(task string) error {
		tasks = append(tasks, task)
		return nil
	})
	f.StringVar(&a.TestLog, "test-log", "", "include a test log, grouping consecutive Go RUN/PASS IDs")
	f.Func("match", "return numbered literal matches from positional files", func(s string) error {
		if s == "" {
			return fmt.Errorf("expected a nonempty literal")
		}
		a.Match = s
		return nil
	})
	f.IntVar(&a.Context, "context", 0, "surrounding lines for --match (0-20)")
	f.Func("include", "include a whole file even with --match (repeatable)", func(path string) error {
		a.Include = append(a.Include, path)
		return nil
	})
	if err := parseFlags(f, args); err != nil {
		return err
	}
	provided := map[string]bool{}
	f.Visit(func(flag *flag.Flag) { provided[flag.Name] = true })
	if provided["check-answers"] {
		if f.NArg() != 0 || f.NFlag() != 1 {
			return fmt.Errorf("use --check-answers COUNT on its own")
		}
		return checkAnswers(os.Stdin, os.Stdout, *check)
	}
	if *answerJSON && (!*auto || *oneLine) {
		return fmt.Errorf("--answers-json requires --auto and excludes --one-line")
	}
	if *fromStdin {
		if !*auto || provided["task"] {
			return fmt.Errorf("--tasks-stdin requires --auto and excludes --task")
		}
		var err error
		tasks, err = readQuestions(os.Stdin)
		if err != nil {
			return err
		}
	}
	if provided["related"] && *related == "" {
		return fmt.Errorf("--related requires a name")
	}
	c.RelatedLimits = c.Limits
	if !provided["max-lines"] {
		c.RelatedLimits.Lines = 1200
	}
	if !provided["max-chars"] {
		c.RelatedLimits.Chars = 48000
	}
	if *related != "" {
		c.Limits = c.RelatedLimits
	}
	if *related == "" && (provided["lang"] || provided["depth"]) {
		return fmt.Errorf("--lang and --depth require --related")
	}
	if *related != "" && (*auto || len(tasks) > 1 || f.NArg() != 0 || len(a.Include) > 0 || a.TestLog != "" || a.Match != "" || a.Context != 0) {
		return fmt.Errorf("--related takes one name and at most one --task without other selectors")
	}
	if c.TraceInputs && !*auto {
		return fmt.Errorf("--trace-inputs requires --auto")
	}
	if c.FollowLocations && !*auto {
		return fmt.Errorf("--follow-locations requires --auto")
	}
	if *agent != "" && !*auto {
		return fmt.Errorf("--agent requires --auto")
	}
	if *oneLine && (!*auto || len(tasks) < 2) {
		return fmt.Errorf("--one-line requires --auto and multiple --task flags")
	}
	a.Paths = f.Args()
	if c.Limits.Chars < 1 || c.Limits.Chars > 262144 || c.Limits.Lines < 1 || c.Limits.Lines > 10000 {
		return fmt.Errorf("invalid prompt limits (see --help)")
	}
	root, err := filepath.Abs(c.Root)
	if err != nil {
		return err
	}
	c.Root = root
	start := time.Now()
	e := analytics.Event{Tool: "brief", Failed: true}
	defer func() {
		if e.Failed {
			e.Comparable = false
		}
		analytics.Record(root, e, start)
	}()
	var body string
	ctx := analytics.WithEvent(context.Background(), &e)
	if *related != "" {
		if len(tasks) == 1 {
			a.Task = tasks[0]
		}
		body, err = c.RelatedBrief(ctx, *lang, *related, *depth, a.Task)
	} else if *auto {
		if len(a.Paths)+len(a.Include) > 0 || a.TestLog != "" || a.Match != "" || a.Context != 0 {
			return fmt.Errorf("--auto uses --task without manual selectors")
		}
		if *answerJSON {
			body, err = c.JSONAnswerBrief(ctx, tasks, *agent)
		} else {
			body, err = c.AgentBriefs(ctx, tasks, *agent)
		}
	} else {
		if len(tasks) > 1 {
			return fmt.Errorf("multiple --task flags require --auto")
		}
		if len(tasks) == 1 {
			a.Task = tasks[0]
		}
		body, err = c.Brief(ctx, a)
	}
	if err != nil {
		return err
	}
	if *oneLine {
		body += fmt.Sprintf("\nOutput contract: exactly %d lines in question order, each formatted as N. answer. Give only the requested values on each line. No headings, explanations, Markdown or extra labels. Resolve contradictions before replying. If an answer cannot be established, write UNRESOLVED on that line.\n", len(tasks))
		if !fits(body, c.Limits) {
			return fmt.Errorf("brief with answer format exceeds budget")
		}
	}
	n, err := io.WriteString(os.Stdout, body)
	e.Returned = int64(n)
	e.Failed = err != nil
	return err
}
