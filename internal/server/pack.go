package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"tokensaver/internal/analytics"
	"tokensaver/internal/analyze"
	"tokensaver/internal/inspect"
)

// packFile always reads the named file afresh. The packed stream includes
// its own integrity check, so a truncated stream is never returned.
func (c Config) packFile(ctx context.Context, a CondenseInput) (string, error) {
	if !c.InspectTools || c.BatchOnly {
		return "", opDisabled("pack")
	}
	if a.Path == "" || a.Cache || c.Limits.Strip || a.Source || len(a.Files) > 0 || a.Command != "" || a.Name != "" || a.Task != "" || a.Diagnostics {
		return "", badArguments(errors.New("pack requires a single whole-file path without filtering or cache"))
	}
	keep := a.Args
	if a.Match != "" {
		if len(keep) != 0 {
			return "", badArguments(errors.New("choose match or args for pack"))
		}
		keep = []string{a.Match}
	}
	if len(keep) > 8 {
		return "", badArguments(errors.New("pack accepts up to eight literals"))
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	path := a.Path
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(c.Root, path)
		if err != nil {
			return "", err
		}
	}
	data, err := inspect.ReadSource(ctx, root, path)
	if err != nil {
		return "", err
	}
	raw := string(data)
	if holdsCredential(raw) {
		return "", errSensitive
	}
	radius := 0
	if a.Context != nil {
		if len(keep) == 0 {
			return "", badArguments(errors.New("pack context requires a literal match"))
		}
		radius = *a.Context
	}
	text, err := analyze.PackForPage(raw, keep, radius, c.Limits.Lines)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	// A table may be shorter in bytes but add header lines. Preserve
	// single-call reads when the literal already fits both budgets.
	if len(text) < len(raw) && !fits(text, c.Limits) && fits(raw, c.Limits) {
		text = raw
	}
	limits := c.Limits
	if a.Since != "" {
		limits.Chars, limits.Lines = 262144, 10000
	}
	if !fits(text, limits) {
		if a.Since == "" {
			return "", fmt.Errorf("%w (for paged pack retry with since=page)", inspect.ErrBudget)
		}
		return "", inspect.ErrBudget
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		e.Original = int64(len(data))
		e.Comparable = true
	}
	if a.Since != "" {
		return c.resultPage(ctx, text, a.Since, []any{"pack-page-v2", c.Root, a.Path, keep, radius, c.Limits.Chars, c.Limits.Lines})
	}
	return text, nil
}
