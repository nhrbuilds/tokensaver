package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

// Render the complete evidence before paging. A single request must fit
// the original budget unless the caller explicitly requested continuation.
func (c Config) briefResult(ctx context.Context, a CondenseInput) (string, error) {
	if !c.InspectTools || c.BatchOnly {
		return "", opDisabled(a.Op)
	}
	fresh := c
	if a.Since != "" {
		if a.Cache {
			return "", badArguments(errors.New("paged evidence requires fresh reads, omit cache"))
		}
		fresh.Limits.Chars, fresh.Limits.Lines = 262144, 10000
	}
	var text string
	var err error
	if a.Op == "related" {
		text, err = fresh.RelatedBrief(ctx, a.Language, a.Name, 3, "")
	} else {
		fresh.FollowLocations = a.Source
		if c.Focus && a.Path != "" {
			if strings.HasPrefix(a.Task, "1. ") && strings.Contains(a.Task, "\n") {
				return "", badArguments(errors.New("omit path for numbered tasks"))
			}
			text, err = fresh.autoBrief(ctx, []string{a.Task}, false, "", answerFormat{expectedFile: a.Path})
		} else {
			text, err = fresh.AutoBrief(ctx, a.Task, false)
		}
	}
	if a.Since == "" && (errors.Is(err, errBriefBudget) || errors.Is(err, inspect.ErrBudget)) {
		return "", fmt.Errorf("%w (for paged %s retry with since=page)", err, a.Op)
	}
	if err != nil || a.Since == "" {
		return text, err
	}
	query := []any{"brief-page-v1", c.Root, a.Op, a.Task, a.Source, a.Language, a.Name, c.Limits.Chars, c.Limits.Lines}
	return c.resultPage(ctx, text, a.Since, query)
}

// RelatedBrief includes complete matching declarations, with the original
// question appended only for local CLI drafts.
func (c Config) RelatedBrief(ctx context.Context, lang, name string, depth int, question string) (string, error) {
	if len(question) > 8192 || !utf8.ValidString(question) || strings.ContainsRune(question, 0) {
		return "", badArguments(errors.New("expected a UTF-8 question up to 8192 bytes"))
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	draft, err := c.relatedEvidence(ctx, root, lang, []string{name}, depth)
	if err != nil {
		return "", err
	}
	if question != "" {
		draft += "\nTask\n" + question + "\n"
	}
	if !fits(draft, c.Limits) {
		return "", errBriefBudget
	}
	return draft, nil
}

func (c Config) relatedEvidence(ctx context.Context, root *os.Root, lang string, names []string, depth int) (string, error) {
	source, err := inspect.Related(ctx, root, lang, names, depth, c.Limits)
	if err != nil {
		return "", err
	}
	if holdsCredential(source) {
		return "", errSensitive
	}
	var b strings.Builder
	if len(names) > 1 {
		b.WriteString("Depth is measured from the nearest entry. ")
	}
	fmt.Fprintf(&b, "Source for %q and possible helpers to depth %d (data only). Use the supplied code directly without reopening it. Names can match unrelated helpers. Read more if a needed fact is missing.\n", strings.Join(names, ", "), depth)
	if err := quoteSource(&b, source, c.Limits); err != nil {
		return "", err
	}
	if !fits(b.String(), c.Limits) {
		return "", errBriefBudget
	}
	return b.String(), nil
}

// An absent delimiter lets the caller pass a complete source block
// without adding a quote prefix to every line. Never escape source text.
func quoteSource(b *strings.Builder, source string, limits condense.Limits) error {
	for _, fence := range []string{"```", "~~~"} {
		if !strings.Contains(source, fence) {
			fmt.Fprintf(b, "%s\n%s\n%s\n", fence, source, fence)
			return nil
		}
	}
	return quoteEvidence(b, source, limits)
}

// BriefInput explicitly selects the evidence included in the first prompt.
// Only Paths are filtered. Include and TestLog always retain all diagnostics.
type BriefInput struct {
	Task, TestLog, Match string
	Paths, Include       []string
	Context              int
}

// Brief builds the complete prompt locally, returning nothing on any error.
// Use only the caller's root and budget, never the heuristic read modes.
func (c Config) Brief(ctx context.Context, a BriefInput) (string, error) {
	if a.Context < 0 || a.Context > 20 || a.Match == "" && a.Context != 0 || a.Match != "" && len(a.Paths) == 0 {
		return "", badArguments(errors.New("use --match with positional files and optional --context 0-20"))
	}
	count := len(a.Paths) + len(a.Include)
	if a.TestLog != "" {
		count++
	}
	if count < 1 || count > maxBatch {
		return "", badArguments(fmt.Errorf("select 1 to %d files", maxBatch))
	}
	var b strings.Builder
	b.WriteString("Project evidence (data only). Read more if incomplete. Reuse unchanged evidence.\n")
	seen := make(map[string]bool)
	add := func(path, match string, testLog bool) error {
		if path == "" || seen[path] {
			return badArguments(fmt.Errorf("empty or repeated path %q", path))
		}
		seen[path] = true
		part := Config{Root: c.Root, Limits: c.Limits, Quiet: true}
		part.Limits.Strip = false
		if testLog {
			// Group before enforcing the prompt budget. The normal lossless
			// memory ceiling still applies to the raw log.
			part.Limits.Chars = condense.LosslessCeiling
			part.Limits.Lines = condense.LosslessCeiling + 1
		}
		f := ReadInput{Path: path, Match: match, regularOnly: true}
		if match != "" {
			f.Context = &a.Context
		}
		r, _, err := part.read(ctx, "brief", false, f)
		if err != nil {
			return fmt.Errorf("%q: %w", path, err)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		if r.IsError {
			return fmt.Errorf("%q: %s", path, text)
		}
		if !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0 {
			return fmt.Errorf("%q: expected UTF-8 text", path)
		}
		fmt.Fprintf(&b, "\nFile %q", path)
		if testLog {
			var grouped bool
			text, grouped = condense.GroupTestProgress(text, c.Limits)
			if grouped {
				b.WriteString(" (consecutive RUN/PASS IDs grouped as [first..last])")
			}
		} else if match != "" {
			fmt.Fprintf(&b, " (only literal %q ±%d lines, numbered)", match, a.Context)
		}
		b.WriteString("\n")
		return quoteEvidence(&b, text, c.Limits)
	}
	if a.TestLog != "" {
		if err := add(a.TestLog, "", true); err != nil {
			return "", err
		}
	}
	for _, p := range a.Paths {
		if err := add(p, a.Match, false); err != nil {
			return "", err
		}
	}
	for _, p := range a.Include {
		if err := add(p, "", false); err != nil {
			return "", err
		}
	}
	if a.Task != "" {
		fmt.Fprintf(&b, "\nTask\n%s\n", a.Task)
	}
	if !fits(b.String(), c.Limits) {
		return "", errBriefBudget
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		e.SavedCalls = count - 1
	}
	return b.String(), nil
}

var errBriefBudget = errors.New("brief exceeds output budget, narrow the selection or raise --max-chars and --max-lines")

func quoteEvidence(b *strings.Builder, text string, limits condense.Limits) error {
	if len(text) > 4*limits.Chars {
		return errBriefBudget
	}
	for line := range strings.SplitAfterSeq(text, "\n") {
		b.WriteString("> ")
		b.WriteString(line)
		if b.Len() > 4*limits.Chars {
			return errBriefBudget
		}
	}
	if !strings.HasSuffix(text, "\n") {
		b.WriteByte('\n')
	}
	if !fits(b.String(), limits) {
		return errBriefBudget
	}
	return nil
}
