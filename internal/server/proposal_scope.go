package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"tokensaver/internal/inspect"
	"tokensaver/internal/patch"
)

// LimitFunctions resolves the same selector for the local prompt and diff.
// Never substitute a complete file when a requested name cannot be found.
func (p *Proposal) LimitFunctions(ctx context.Context, names []string) error {
	if len(names) == 0 || len(names) > 8 || len(p.Targets) == 0 || len(p.Create) != 0 || p.Numbered {
		return errors.New("--within requires 1–8 distinct function names and existing targets only")
	}
	for i, name := range names {
		if !codeWord.MatchString(name) || slices.Contains(names[:i], name) {
			return errors.New("--within requires distinct function identifiers")
		}
	}
	scope := &patch.Scope{Names: slices.Clone(names)}
	var headers []string
	found := make(map[string]bool)
	for _, file := range p.Targets {
		list, err := inspect.EditableFunctions(ctx, file.Path, []byte(file.Text), names)
		if err != nil {
			return err
		}
		var ranges []patch.Interval
		headers = append(headers, list.Header)
		for _, sym := range list.Functions {
			found[sym.Name] = true
			ranges = append(ranges, patch.Interval{First: sym.First, Last: sym.Last})
		}
		scope.Files = append(scope.Files, ranges)
	}
	for _, name := range names {
		if !found[name] {
			return fmt.Errorf("no function %q in the edit targets", name)
		}
	}
	p.scope, p.Numbered, p.headers = scope, true, headers
	return nil
}

func (p Proposal) rangeBase() string {
	if p.scope != nil {
		return p.scope.Base(p.Targets, p.Context)
	}
	return patch.NumberedBase(p.Targets, p.Context)
}

func (c Config) writeFunctions(ctx context.Context, b *strings.Builder, file patch.File, header string, spans []patch.Interval) error {
	fmt.Fprintf(b, " %q\n", file.Path)
	if header != "" {
		b.WriteString("Read-only header\n")
		if err := quoteEvidence(b, strings.TrimRight(header, "\r\n"), c.Limits); err != nil {
			return err
		}
		b.WriteByte('\n')
	}
	var line int
	for text := range strings.SplitSeq(file.Text, "\n") {
		if err := ctx.Err(); err != nil {
			return err
		}
		line++
		if line < spans[0].First {
			continue
		}
		if line == spans[0].First {
			fmt.Fprintf(b, "Lines %d-%d\n", spans[0].First, spans[0].Last)
		}
		if b.Len()+len(text) > 4*c.Limits.Chars {
			return errBriefBudget
		}
		fmt.Fprintf(b, "%d|%s\n", line, strings.TrimSuffix(text, "\r"))
		if line == spans[0].Last {
			spans = spans[1:]
			if len(spans) == 0 {
				return nil
			}
		}
	}
	return errors.New("incomplete function selection")
}
