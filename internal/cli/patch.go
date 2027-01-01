package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"tokensaver/internal/patch"
	"tokensaver/internal/server"
)

func patchCommand(args []string) error {
	const usage = `usage: tokensaver patch prompt --task Q [--focus NAME | --match TEXT | --numbered | --within NAME] [--context FILE] [--context-match TEXT] [--create PATH] [--structured] [FILE ...]
       tokensaver patch diff [--match TEXT | --numbered | --within NAME] [--context FILE] [--create PATH] [--structured] [FILE ...] < reply.json
       tokensaver patch replace --match OLD --with NEW [--expect N] [--word] FILE ...
Both patch replace and prompt/diff --replace change ALL occurrences, including comments and strings.
Use --word to exclude adjacent word characters. Repeat --match and --with in corresponding order.
Repeat --task to combine up to eight requests. --structured uses the Codex schema for the chosen edit format.
Repeat --numbered for edits by original line range, or --match in both commands to edit only lines containing the specified literals.
Repeat --create in both commands for new files. New targets follow existing ones.
Print a prompt or a proposed unified diff. Does not edit files or call a model.`
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(os.Stdout, usage)
		return err
	}
	if args[0] == "replace" {
		return patchReplace(args[1:])
	}
	if args[0] != "prompt" && args[0] != "diff" {
		return errors.New(usage)
	}
	prompt := args[0] == "prompt"
	var c server.Config
	var tasks []string
	var extra, focus, matches, contextMatches, create, within []string
	fs := flag.NewFlagSet("patch "+args[0], flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), usage); fs.PrintDefaults() }
	structured := fs.Bool("structured", false, "use JSON objects with the Codex structured helper (repeat for diff)")
	numbered := fs.Bool("numbered", false, "use inclusive original line ranges with complete targets (repeat for diff)")
	replace := fs.Bool("replace", false, "replace every occurrence of each --match uniformly, including comments and strings")
	word := fs.Bool("word", false, "require no adjacent Unicode letters, numbers, marks or connector punctuation for replacements")
	fs.StringVar(&c.Root, "root", ".", "project root")
	fs.Func("within", "allow edits only within selected functions (repeat in both commands)", func(s string) error { within = append(within, s); return nil })
	fs.Func("create", "new project file to propose, repeat in order for diff (exact edits only)", func(s string) error { create = append(create, s); return nil })
	fs.Func("match", "select 1–8 literals (whole lines by default, every occurrence in replacement mode)", func(s string) error { matches = append(matches, s); return nil })
	fs.Func("context", "read-only evidence, repeat in the same order for diff", func(s string) error { extra = append(extra, s); return nil })
	if prompt {
		fs.Func("context-match", "select functions surrounding a literal in read-only source context (repeatable)", func(s string) error { contextMatches = append(contextMatches, s); return nil })
		fs.Func("task", "change to propose, repeat for up to eight related requests", func(s string) error {
			if len(tasks) >= 8 || len(s) > 8192 || strings.TrimSpace(s) == "" || !patch.ValidText(s) {
				return errors.New("provide 1–8 nonblank UTF-8 tasks within 8192 bytes")
			}
			tasks = append(tasks, s)
			return nil
		})
		fs.Func("focus", "focus large target files on a declaration (repeatable)", func(s string) error { focus = append(focus, s); return nil })
		fs.IntVar(&c.Limits.Chars, "max-chars", 12000, "prompt character limit")
		fs.IntVar(&c.Limits.Lines, "max-lines", 300, "prompt line limit")
	}
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if fs.NArg() == 0 && len(create) == 0 {
		return errors.New(usage)
	}
	if len(within) > 0 && (*numbered || *replace || len(matches)+len(focus)+len(create) > 0) {
		return errors.New("--within cannot be combined with --numbered, --replace, --match, --focus or --create")
	}
	if *word && !*replace {
		return errors.New("--word requires --replace or patch replace")
	}
	if *replace && (len(matches) == 0 || *structured || *numbered || len(create)+len(focus)+len(contextMatches) > 0) {
		return errors.New("uniform replacement requires --match and existing targets, with optional --word and full --context for model proposals")
	}
	if len(create) > 0 && (*numbered || len(matches) > 0) {
		return errors.New("--create cannot be combined with --numbered or --match")
	}
	if *numbered && (len(matches) > 0 || len(focus) > 0) {
		return errors.New("--numbered requires complete targets without --focus or --match")
	}
	if len(matches) > 0 {
		if len(focus) > 0 {
			return errors.New("choose --focus or --match")
		}
		if err := patch.ValidateMatches(matches); err != nil {
			return err
		}
	}
	if prompt && (c.Limits.Chars < 1 || c.Limits.Chars > 262144 || c.Limits.Lines < 1 || c.Limits.Lines > 10000) {
		return errors.New("invalid prompt limits")
	}
	ctx := context.Background()
	var reply []byte
	if !prompt {
		if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			return errors.New("pipe a JSON proposal or redirect a reply file into tokensaver patch diff")
		}
		var err error
		reply, err = io.ReadAll(io.LimitReader(os.Stdin, patch.MaxResponse+1))
		if err != nil {
			return err
		}
		if len(reply) > patch.MaxResponse {
			return errors.New("proposal exceeds 256 KiB")
		}
	}
	p, err := c.ReadProposal(ctx, fs.Args(), extra, create...)
	if err != nil {
		return err
	}
	p.Numbered = *numbered
	p.Structured = *structured
	if len(within) > 0 {
		if err := p.LimitFunctions(ctx, within); err != nil {
			return err
		}
	}
	var body string
	if prompt {
		if len(tasks) == 0 {
			return errors.New("provide --task")
		}
		task := tasks[0]
		if len(tasks) > 1 {
			var list strings.Builder
			list.WriteString("Address all requests in a single proposal.\n")
			for i, s := range tasks {
				if i > 0 {
					list.WriteByte('\n')
				}
				fmt.Fprintf(&list, "%d. %s", i+1, s)
			}
			if p.Structured {
				list.WriteString("\nBefore answering, check every requirement against the combined result. For tests, trace imports, inputs and expected outputs. Verify they pass on the new code and expose the original errors.")
			}
			task = list.String()
		}
		if *replace {
			body, err = c.ReplacementPrompt(p, task, matches, *word)
		} else {
			body, err = c.ProposalPrompt(ctx, p, task, focus, contextMatches, matches...)
		}
	} else if *replace {
		body, err = p.ReplacementDiff(matches, *word, reply)
	} else {
		body, err = p.Diff(reply, matches...)
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(os.Stdout, body)
	return err
}

func patchReplace(args []string) error {
	var c server.Config
	var matches, values []string
	var expected []int
	fs := flag.NewFlagSet("patch replace", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: tokensaver patch replace --match OLD --with NEW [--expect N] [--word] FILE ...")
		fmt.Fprintln(fs.Output(), "Print a diff for ALL occurrences including strings and comments. Does not write files. Repeat flags in corresponding order.")
		fs.PrintDefaults()
	}
	fs.StringVar(&c.Root, "root", ".", "project root")
	fs.Func("match", "original literal, repeat for up to eight", func(s string) error { matches = append(matches, s); return nil })
	fs.Func("with", "replacement literal, one per --match", func(s string) error { values = append(values, s); return nil })
	fs.Func("expect", "require this many occurrences across all targets, one count per --match", func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return errors.New("expected a positive occurrence count")
		}
		expected = append(expected, n)
		return nil
	})
	word := fs.Bool("word", false, "exclude matches next to Unicode letters, numbers, marks or connector punctuation")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := patch.ValidateMatches(matches); err != nil {
		return err
	}
	if len(matches) != len(values) {
		return errors.New("supply one --with per --match")
	}
	p, err := c.ReadProposal(context.Background(), fs.Args(), nil)
	if err != nil {
		return err
	}
	diff, err := p.Replace(matches, *word, values, expected)
	if err != nil {
		return err
	}
	_, err = io.WriteString(os.Stdout, diff)
	return err
}
