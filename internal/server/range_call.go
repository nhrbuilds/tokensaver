package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"unicode/utf8"
)

// rangeOffer is the fallback for files that cannot be paged by select. Find a
// constant stride safe for every page, including the line numbers read adds.
// Only the first call is offered, after probing it against this server.
func (p prober) rangeOffer(sent arguments) string {
	var a CondenseInput
	if json.Unmarshal(p.call.Params.Arguments, &a) != nil || a.Path == "" || a.Since != "" && a.Since != "view" {
		return ""
	}
	limits, err := p.config.limitsFor(Options{MaxLines: a.MaxLines, MaxChars: a.MaxChars})
	if err != nil {
		return ""
	}
	root, err := os.OpenRoot(p.config.Root)
	if err != nil {
		return ""
	}
	defer root.Close()
	f := fixer{root: root, base: p.config.Root, ctx: p.ctx}
	if !f.regular(a.Path) {
		return ""
	}
	file, err := root.Open(f.relative(a.Path))
	if err != nil {
		return ""
	}
	defer file.Close()

	first, last := 1, math.MaxInt
	if a.StartLine != nil && a.EndLine != nil {
		first, last = *a.StartLine, *a.EndLine
	}
	// Bound the planning buffer even when a file contains no newlines.
	// Four bytes per rune is the maximum for valid UTF-8.
	r := bufio.NewReaderSize(file, 4*limits.Chars+1)
	widest, end := 0, 0
	for n := 1; n <= last; n++ {
		if p.ctx.Err() != nil {
			return ""
		}
		line, err := r.ReadSlice('\n')
		for n < first && err == bufio.ErrBufferFull {
			if p.ctx.Err() != nil {
				return ""
			}
			line, err = r.ReadSlice('\n')
		}
		if err == bufio.ErrBufferFull && (a.Match == "" || bytes.Contains(line, []byte(a.Match))) {
			return lineOverBudget(n, limits.Chars)
		}
		if err != nil && err != io.EOF {
			return ""
		}
		if len(line) == 0 {
			break
		}
		if n < first || a.Match != "" && !bytes.Contains(line, []byte(a.Match)) {
			continue
		}
		if !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 {
			return ""
		}
		end = n
		size := len(strconv.Itoa(n)) + 2 + utf8.RuneCount(line)
		if size > limits.Chars {
			return lineOverBudget(n, limits.Chars)
		}
		widest = max(widest, size)
	}
	// A sparse match cannot be represented as a sequence of contiguous
	// source ranges. Keep its select paging or oversized-line refusal.
	if widest == 0 || a.Match != "" {
		return ""
	}
	step := min(limits.Lines, limits.Chars/widest)
	if step < 1 {
		return ""
	}
	next := arguments{"op": sent["op"], "path": sent["path"]}
	for _, key := range limitKeys {
		if sent.has(key) {
			next[key] = sent[key]
		}
	}
	next.set("start_line", first)
	next.set("end_line", min(first+step-1, end))
	call, err := encodeCall(next)
	if err != nil || !p.works(call) {
		return ""
	}
	total := end - first + 1
	if total <= step {
		return fmt.Sprintf("Use %s for lines %d to %d.", call, first, end)
	}
	return fmt.Sprintf("%s in %d pages. Use %s, then set start_line to the previous end_line + 1 and read %s per call through line %d.", lineCount(total), 1+(total-1)/step, call, lineCount(step), end)
}

func lineOverBudget(n, limit int) string {
	return fmt.Sprintf("Line %d exceeds max_chars %d. No read within this limit can return the full line.", n, limit)
}
