package analyze

import (
	"fmt"
	"strconv"
	"strings"
)

// excerptLine is one line a tool printed under a diagnostic. num is the source
// line it shows, or zero for a label or note that has none.
type excerptLine struct {
	num  int
	text string // everything after the gutter
}

// excerpts collects what was printed under the occurrences of one folded
// diagnostic, so that folding the headers does not lose the source.
type excerpts struct {
	shared string   // the lines relative to the diagnostic's own line
	each   []string // the lines with their own numbers
	seen   int      // occurrences that had lines
	mixed  bool
}

// add records the lines under one occurrence at source line at.
func (e *excerpts) add(at int, block []excerptLine) {
	if len(block) == 0 {
		return
	}
	var rel, own []string
	for _, l := range block {
		if l.num == 0 {
			rel = append(rel, l.text)
			own = append(own, l.text)
			continue
		}
		mark := "@"
		if l.num != at {
			mark = fmt.Sprintf("@%+d", l.num-at)
		}
		rel = append(rel, mark+" |"+l.text)
		own = append(own, strconv.Itoa(l.num)+" |"+l.text)
	}
	key := strings.Join(rel, "\n")
	if e.seen == 0 {
		e.shared = key
	}
	e.mixed = e.mixed || key != e.shared
	e.seen++
	e.each = append(e.each, own...)
}

// lines renders the excerpts of a diagnostic that occurred count times. Equal
// excerpts are written once, "@" meaning each location's line. Differing ones
// are all listed for an error and counted for anything milder.
func (e *excerpts) lines(count int, severity string) []string {
	switch {
	case e.seen == 0:
		return nil
	case count == 1:
		return e.each
	case !e.mixed && e.seen == count:
		return strings.Split(e.shared, "\n")
	case strings.Contains(severity, "error") || severity == "fatal":
		return e.each
	}
	return []string{fmt.Sprintf("[%d source excerpts omitted]", e.seen)}
}

// under writes the excerpt lines indented below their diagnostic.
func (e *excerpts) under(count int, severity string) string {
	var b strings.Builder
	for _, l := range e.lines(count, severity) {
		b.WriteString("\n      " + l)
	}
	return b.String()
}
