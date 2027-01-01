package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/analytics"
	"tokensaver/internal/inspect"
)

// SelectPage rerenders each request, binding the cursor to its query, root,
// offset and complete result. No path or data is recovered from a cursor.
func (c Config) SelectPage(ctx context.Context, files []CondenseFile, scope bool, since, exclude string) (string, error) {
	fresh := c
	fresh.Limits.Chars = 262144
	fresh.Limits.Lines = 10000
	text, err := fresh.selectFiles(ctx, files, inspect.Selection{Scope: scope, Exclude: exclude}, true)
	if err != nil {
		return "", err
	}
	return c.resultPage(ctx, text, since, []any{"selection-page-v1", c.Root, files, scope, exclude, c.Limits.Chars, c.Limits.Lines})
}

// resultPage verifies whole text before returning any continuation.
// A whole file may itself begin with a line resembling a paging header.
func (c Config) resultPage(ctx context.Context, text, since string, query []any) (string, error) {
	if since == "page" && fits(text, c.Limits) {
		if !strings.HasPrefix(text, "page:") && !strings.HasPrefix(text, "page end") {
			return text, nil
		}
		if reply := "page end\n" + text; fits(reply, c.Limits) {
			return reply, nil
		}
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		// The same data is scanned on each page. Do not count the whole selection
		// multiple times or credit a saving from looking at only one part.
		e.Comparable = false
		e.SavedCalls = 0
		e.Original = 0
	}
	header, err := json.Marshal(query)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	hash.Write(header)
	hash.Write([]byte{0})
	hash.Write([]byte(text))
	id := hash.Sum(nil)
	cursor := func(offset int) string {
		pos := strconv.Itoa(offset)
		digest := sha256.Sum256(append([]byte(pos), id...))
		return "page:" + pos + ":" + base64.RawURLEncoding.EncodeToString(digest[:])
	}
	offset := 0
	if since != "page" {
		pos, _, _ := strings.Cut(strings.TrimPrefix(since, "page:"), ":")
		offset, err = strconv.Atoi(pos)
		if err != nil || offset <= 0 || offset >= len(text) || text[offset-1] != '\n' || since != cursor(offset) {
			return "", errors.New("invalid or stale selection cursor, discard prior pages and restart with page")
		}
		if reply := "page end\n" + text[offset:]; fits(reply, c.Limits) {
			return reply, nil
		}
	}
	// Never split a line, including CRLF. Budget for the longest offset.
	chars := c.Limits.Chars - len(cursor(len(text))) - 1
	lines := c.Limits.Lines - 1
	// Refuse impossible requests before sending even a partial first page.
	// A long line is still valid if the entire suffix fits the final page.
	if offset == 0 {
		pos := 0
		for line := range strings.SplitAfterSeq(text, "\n") {
			if utf8.RuneCountInString(line) > chars {
				if !fits("page end\n"+text[pos:], c.Limits) {
					return "", inspect.ErrBudget
				}
				break
			}
			pos += len(line)
		}
	}
	end := offset
	for line := range strings.SplitAfterSeq(text[offset:], "\n") {
		chars -= utf8.RuneCountInString(line)
		if chars < 0 || lines <= 0 {
			break
		}
		end += len(line)
		lines--
	}
	if end == offset || end >= len(text) {
		return "", inspect.ErrBudget
	}
	return cursor(end) + "\n" + text[offset:end], nil
}
