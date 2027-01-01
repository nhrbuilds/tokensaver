package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

const viewPrefix = "view:"

// Views compare the exact output of a fresh request. They are caller-held,
// never persisted, and say nothing about bytes outside the selected view.
func validView(s string) bool {
	if s == "view" {
		return true
	}
	raw, ok := strings.CutPrefix(s, viewPrefix)
	if !ok || len(raw) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(b) == sha256.Size
}

func (c Config) validRecheck(since string) bool {
	if validView(since) {
		return true
	}
	_, ok := inspect.DeltaBase(since)
	return ok && !c.NoCache && c.InspectTools && !c.BatchOnly
}

func (c Config) delta(text, since string, query any, limits condense.Limits) (string, error) {
	if c.NoCache || c.BatchOnly || !c.InspectTools || c.Compact || c.Diagnostics || c.Adaptive || limits.Strip {
		return "", badArguments(errors.New("delta requires an exact result and an enabled digest cache"))
	}
	if holdsCredential(text) {
		return "", errSensitive
	}
	// Numbered ranges of the same file can share lines as the window moves.
	// Keep ordinary reads and literal searches in distinct scopes.
	if a, ok := query.(ReadInput); ok && a.StartLine != nil {
		query = []string{"range", a.Path}
	}
	return inspect.TextDelta(text, since, cache.Key(c.Root, query), c.Store, limits)
}

// FilterDelta compares the entire freshly rendered stdin stream.
func (c Config) FilterDelta(text, since string) (string, error) {
	return c.delta(text, since, "stdin", c.Limits)
}

func (c Config) viewResult(since string, query any, limits condense.Limits, result *mcp.CallToolResult, err error) (*mcp.CallToolResult, any, error) {
	if err != nil || result.IsError {
		return result, nil, err
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if !validView(since) {
		reply, err := c.delta(text, since, query, limits)
		if !c.Quiet && err == nil {
			log.Printf("delta_bytes=%d returned_bytes=%d unchanged=%t", len(text), len(reply), reply == "delta unchanged\n")
		}
		return textResult(reply, err)
	}
	// Include the selector and root so two unrelated requests with identical
	// output cannot suppress each other. Never accept a caller-supplied path
	// or digest as evidence that the current read is still allowed.
	header, err := json.Marshal([]any{"view-v1", c.Root, query})
	if err != nil {
		return nil, nil, err
	}
	h := sha256.New()
	h.Write(header)
	h.Write([]byte{0})
	h.Write([]byte(text))
	tag := viewPrefix + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	reply := "view unchanged\n"
	if tag != since {
		reply = tag + "\n" + text
	}
	if !fits(reply, limits) {
		return nil, nil, inspect.ErrBudget
	}
	if !c.Quiet {
		log.Printf("view_bytes=%d returned_bytes=%d unchanged=%t", len(text), len(reply), tag == since)
	}
	return textResult(reply, nil)
}

func (c Config) readView(ctx context.Context, name string, cached bool, a ReadInput, l condense.Limits) (*mcp.CallToolResult, any, error) {
	if c.BatchOnly || cached || c.Compact || c.Diagnostics || c.Adaptive || l.Strip || !c.validRecheck(*a.Since) {
		return nil, nil, badArguments(errors.New("use view, delta or a valid tag with an exact uncached read (delta needs a digest cache)"))
	}
	since := *a.Since
	a.Since = nil
	fresh := c
	fresh.Quiet = true
	result, _, err := fresh.read(ctx, name, false, a)
	return c.viewResult(since, a, l, result, err)
}
