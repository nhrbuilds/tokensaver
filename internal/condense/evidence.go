package condense

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
	"unicode/utf8"
)

// Toolchains report locations differently, including MSBuild's file(line,column)
// format, Laravel stack frames, Rust arrows and Flutter package URIs.
var frame = lazyre.New(`(?i)\.(go|cs|cshtml|razor|rb|php|rs|cc|cpp|h|hpp|dart|vue|js|jsx|ts|tsx|mjs|cjs|py|kt|kts|java|lua|sh|bash|swift):[0-9]+(:[0-9]+)?([ ):]|$)|\.(cs|cshtml|razor|csproj|php|ts|tsx)\([0-9]+(,[0-9]+)*\)|\.cs:line [0-9]+|\.(sh|bash): line [0-9]+|\.php on line [0-9]+`)
var failure = lazyre.New(`(?i)\b(panicked at|undefined reference|unhandled exception|segmentation fault|stack traceback|traceback|syntaxerror|nameerror|typeerror|referenceerror|argumenterror|nosuchmethoderror|assertionerror|noMethodError|runtimeexception|fatalerror)\b|^\s*(E +[[:alpha:]]|Failure/Error:|Failures:|FAILURES!|CS[0-9]{4}:|MSB[0-9]{4}:|NU[0-9]{4}:|TS[0-9]{4}:|\[vite:|\[nuxt\]|e: file:|[×✕✖❌])`)
var zeroSummary = lazyre.New(`(?i)^\s*0 (errors?(\(s\))?|failures?|failed)\s*$`)
var trace = lazyre.New(`(?i)traceback \(most recent call last\)|goroutine [0-9]+ \[|^\s*(at |File ".+", line |Caused by:|[a-z0-9_.$]+(error|exception):)|runtime error|--- FAIL:|assertion failed|\b(expected|actual|want|got):`)

// Focus is opt-in. It holds only recent context and selected numbered lines.
// An over-budget selection is never returned as if complete.
type Focus struct {
	Adaptive, Log        bool
	Context              int
	prior                []string
	through, last, chars int
	lines                []string
	overflow, invalid    bool
}

func (f *Focus) include(n int, s string, l Limits) {
	if n <= f.last || f.overflow {
		return
	}
	line := strconv.Itoa(n) + " " + s
	f.chars += utf8.RuneCountInString(line) + 1
	if f.chars > l.Chars || len(f.lines) >= l.Lines {
		f.overflow = true
		f.lines = nil
		f.prior = nil
		return
	}
	f.lines = append(f.lines, line)
	f.last = n
}

func (f *Focus) observe(n int, s string, l Limits) {
	if !f.Log || f.overflow {
		return
	}
	clean := ansi.ReplaceAllString(s, "")
	if !zeroSummary.MatchString(clean) && (critical.MatchString(clean) || diagnostic.MatchString(clean) || trace.MatchString(clean) || frame.MatchString(clean) || failure.MatchString(clean)) {
		for i, line := range f.prior {
			f.include(n-len(f.prior)+i, line, l)
		}
		f.through = n + f.Context
	}
	if n <= f.through {
		f.include(n, s, l)
	}
	if f.Context > 0 && !f.overflow {
		if len(f.prior) == f.Context {
			copy(f.prior, f.prior[1:])
			f.prior = f.prior[:len(f.prior)-1]
		}
		f.prior = append(f.prior, s)
	}
}

func (f *Focus) validate(data []byte) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		f.invalid = true
	}
}

// FinishChecked preserves full text or complete grouped progress when possible.
// Otherwise only explicitly designated logs can use a diagnostic excerpt. A
// literal lookup fails if even one matching line cannot be returned.
func (w *Writer) FinishChecked() (string, error) {
	if w.lossless && w.Match != "" && !w.lossOver {
		return w.matches.finish(w.Match, w.Limits)
	}
	f := w.Focus
	if f == nil {
		return w.Finish(), nil
	}
	text := w.Finish()
	if f.invalid || w.longLine {
		return "", errors.New("binary, invalid UTF-8 or oversized line; inspect the original")
	}
	if f.Adaptive {
		full := !w.clipped && len(w.tail) == 0 && w.headChars <= w.Chars+1
		if full {
			return strings.Join(w.head, "\n"), nil
		}
		if w.progress.used && !w.progress.overflow {
			return text, nil
		}
		if !f.Log {
			return "", errors.New("source exceeds budget; use symbols, --match or increase limits")
		}
	}
	if len(f.lines) == 0 && !f.overflow {
		return "", errors.New("no recognized diagnostics; inspect the original before drawing conclusions")
	}
	header := fmt.Sprintf("[diagnostic excerpts: %d of %d lines]", len(f.lines), w.lineNo)
	if f.overflow || len(f.lines)+1 > w.Lines || len(header)+f.chars > w.Chars {
		return "", errors.New("diagnostic excerpts exceed budget; increase limits or narrow the input")
	}
	return header + "\n" + strings.Join(f.lines, "\n"), nil
}
