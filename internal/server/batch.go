package server

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

const maxBatch = 16

// BatchInput is one batch_read call.
type BatchInput struct {
	Since string      `json:"since,omitempty"`
	Files []ReadInput `json:"files" jsonschema:"One to sixteen files. Set match per file for literal searches."`
}

// Batch shares the server's output budget across the whole response. Reserve
// all labels before allocating content so the last file always gets a share.
func (c Config) Batch(ctx context.Context, a BatchInput) (*mcp.CallToolResult, any, error) {
	n := len(a.Files)
	if n < 1 || n > maxBatch {
		return nil, nil, badArguments(fmt.Errorf("expected 1 to %d files", maxBatch))
	}
	heuristic := c.Compact || c.Adaptive || c.Diagnostics
	if a.Since != "" {
		if heuristic || c.Limits.Strip || c.BatchOnly || !c.validRecheck(a.Since) {
			return nil, nil, badArguments(errors.New("batch rechecks require an exact read and valid tag"))
		}
		for _, file := range a.Files {
			if file.Since != nil {
				return nil, nil, badArguments(errors.New("use one batch tag or per-file tags, never both"))
			}
		}
		since := a.Since
		a.Since = ""
		fresh := c
		fresh.Quiet = true
		result, _, err := fresh.Batch(ctx, a)
		return c.viewResult(since, a, c.Limits, result, err)
	}
	labels := make([]string, n)
	chars, lines := c.Limits.Chars, c.Limits.Lines
	for i, f := range a.Files {
		if f.Path == "" {
			return nil, nil, badArguments(fmt.Errorf("missing path for file %d", i+1))
		}
		if err := checkPathLength(fmt.Sprintf("file %d path", i+1), f.Path); err != nil {
			return nil, nil, err
		}
		if n > 1 {
			if f.Since != nil && strings.HasPrefix(*f.Since, "delta") {
				return nil, nil, badArguments(errors.New("put the delta tag on the entire batch"))
			}
			labels[i] = strconv.Quote(f.Path) + "\n"
			chars -= utf8.RuneCountInString(labels[i])
			lines--
			if heuristic && i > 0 {
				chars--
			}
		}
	}
	if chars < 0 || lines < 0 || heuristic && (chars < n || lines < n) {
		return nil, nil, errors.New("batch labels exceed output budget, request fewer files or raise server limits")
	}
	var b strings.Builder
	failed := false
	for i, f := range a.Files {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		part := c
		// Exact reads can each use the whole per-call limit. Check the
		// composed response after each append, including labels and
		// separators. Only heuristic reads split the remaining space.
		if heuristic {
			part.Limits.Chars = chars / (n - i)
			part.Limits.Lines = lines / (n - i)
		}
		if part.Limits.Chars < 1 || part.Limits.Lines < 1 {
			return nil, nil, errors.New("batch exceeds output budget")
		}
		result, _, err := part.read(ctx, "batch_read", false, f)
		var text string
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			failed = true
			classify(ctx, err)
			text = condense.WithError(err, "", part.Limits)
			if c.mcpReply && failureKind(err) == analytics.KindBudget {
				text = budgetSummary(text)
			}
		} else {
			failed = failed || result.IsError
			text = result.Content[0].(*mcp.TextContent).Text
			if c.mcpReply && result.IsError {
				text = budgetSummary(text)
			}
		}
		if i > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte('\n')
		}
		b.WriteString(labels[i])
		b.WriteString(text)
		if !fits(b.String(), c.Limits) {
			return nil, nil, errors.New("batch exceeds output budget, request fewer files or narrow the match")
		}
		chars -= utf8.RuneCountInString(text)
		lines -= strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
	}
	if e := analytics.CurrentEvent(ctx); e != nil && !failed {
		e.SavedCalls = n - 1
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}, IsError: failed}, nil, nil
}
