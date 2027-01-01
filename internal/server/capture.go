package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"tokensaver/internal/inspect"
)

// SelectCaptures is file-only. MCP can never use the CLI stdin shortcut.
func (c Config) SelectCaptures(ctx context.Context, path string, patterns []string) (string, error) {
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	path = strings.TrimPrefix(path, "./")
	if err := visibleFile(root, path); err != nil {
		return "", err
	}
	data, err := inspect.ReadSource(ctx, root, filepath.FromSlash(path))
	if err != nil {
		return "", err
	}
	return c.CaptureText(ctx, data, patterns)
}

func (c Config) CaptureText(ctx context.Context, data []byte, patterns []string) (string, error) {
	if len(data) > 2<<20 || c.Limits.Strip {
		return "", errors.New("capture requires at most 2 MiB without noise stripping")
	}
	if holdsCredential(string(data)) {
		return "", errSensitive
	}
	rows, err := inspect.CaptureLines(ctx, data, patterns, 4*c.Limits.Chars)
	if err != nil {
		return "", err
	}
	buf, err := json.Marshal(rows)
	if err != nil {
		return "", err
	}
	text := string(buf) + "\n"
	if !fits(text, c.Limits) {
		return "", inspect.ErrBudget
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return text, nil
}
