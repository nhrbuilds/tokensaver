package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/analyze"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
	"tokensaver/internal/guard"
	"tokensaver/internal/inspect"
	"tokensaver/internal/proc"
	"tokensaver/internal/recall"
	"tokensaver/internal/run"
	"tokensaver/internal/version"
)

// Config configures one tokensaver server: the project root it serves, the
// output limits, the private cache and which optional tools are exposed.
type Config struct {
	check                                         *commandCheck
	Root                                          string
	Limits                                        condense.Limits
	Store                                         cache.Store
	Timeout                                       time.Duration
	Shell, NoCache, BatchOnly, Focus              bool
	Compact, Quiet                                bool
	Adaptive, Diagnostics, ForceLog, InspectTools bool
	NoMeasure                                     bool
	TraceInputs                                   bool            // experimental CLI context for multi-function input questions
	FollowLocations                               bool            // per-request opt-in for brief log references
	RelatedLimits                                 condense.Limits // CLI ceiling for one helper or multi-name question
	Radius                                        int
	// history, when set, outlives this config's server: the tray builds a new
	// server for each direct call.
	history *callLog
	// listing marks a directory read for this call's messages.
	// mcpReply rewords command-line advice inside composed replies.
	mcpReply bool
	listing  bool
	// Filters condenses shell-tool output with the TOML filter registry.
	// Nil keeps the generic condenser only. Recall keeps the raw output of
	// filtered runs so the hint line can point at it; its zero value
	// disables the hint.
	Filters *filters.Registry
	Recall  recall.Store
}

// Options are the per-call limits a tool caller may lower.
type Options struct {
	MaxChars   int   `json:"max_chars,omitempty" jsonschema:"Lower the server character limit"`
	MaxLines   int   `json:"max_lines,omitempty" jsonschema:"Lower the server line limit"`
	StripNoise *bool `json:"strip_noise,omitempty" jsonschema:"Remove ANSI colors, trailing spaces and repeated blank lines"`
}

// ReadInput is one condensed_read or cached_read call.
type ReadInput struct {
	regularOnly bool
	Context     *int    `json:"context,omitempty"`
	StartLine   *int    `json:"start_line,omitempty"`
	EndLine     *int    `json:"end_line,omitempty"`
	Since       *string `json:"since,omitempty"`
	Match       string  `json:"match,omitempty" jsonschema:"Find a case-sensitive literal anywhere in the file. Return matching lines with line numbers."`
	Path        string  `json:"path" jsonschema:"File or directory inside the configured root"`
	Options
}

// ShellInput is one condensed_shell call. Timeout is the per-call override
// from the merged tool; zero uses the server default. Shell output is never
// cached: its key cannot see the state the output depends on.
type ShellInput struct {
	GroupPaths bool          `json:"-"`
	Command    string        `json:"command" jsonschema:"Executable name or path (no implicit shell)"`
	Args       []string      `json:"args,omitempty" jsonschema:"Separate arguments. For pipelines use sh with -c explicitly."`
	Timeout    time.Duration `json:"-"`
	Options
}

func (c Config) limitsFor(o Options) (condense.Limits, error) {
	l := c.Limits
	if o.MaxChars < 0 || o.MaxLines < 0 {
		return l, badArguments(errors.New("limits must be positive"))
	}
	if o.MaxChars > 0 {
		l.Chars = min(l.Chars, o.MaxChars)
	}
	if o.MaxLines > 0 {
		l.Lines = min(l.Lines, o.MaxLines)
	}
	if o.StripNoise != nil {
		l.Strip = *o.StripNoise
	}
	return l, nil
}

type operation func(*condense.Writer) error

// recovery is the way back for a command's result, which is clipped when it
// carries an error: a rerun may have side effects, so a clipped result needs a
// recall entry or has to be sent whole. The operation fills it in.
type recovery struct {
	argv []string
	// pathHint is the server-generated suffix on a verified path list.
	// Reuse that entry if the grouped view still exceeds the budget.
	pathHint string
	// body is the text the result shows, data what the recall entry keeps.
	body, data []byte
	// runErr is the command's own failure.
	runErr error
}

// wayBack returns shown, with a recall hint when it lost part of the body. ok
// is false when the hint cannot be given and the body has to go out whole.
func (c Config) wayBack(r *recovery, shown string) (string, bool) {
	if len(r.data) == 0 || strings.Contains(shown, strings.TrimRight(string(r.body), "\n")) {
		return shown, true
	}
	hint, stored := c.recallHint(r.argv, r.data, shown, exitCode(r.runErr))
	if !stored || len(shown)+len(hint) >= len(r.body) {
		return "", false
	}
	return shown + hint, true
}

// holdsCredential reports whether redaction would change text.
func holdsCredential(text string) bool {
	var s recall.Scanner
	io.WriteString(&s, text)
	return s.Found()
}

// fits reports whether text respects the character and line budgets, the same
// test the shared condenser uses.
func fits(text string, l condense.Limits) bool {
	if utf8.RuneCountInString(text) > l.Chars {
		return false
	}
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1 <= l.Lines
}

// maxPathBytes bounds path-like input passed to the operating system. Longer
// input is refused before an OS error can echo it back unchanged.
const maxPathBytes = 4096

// checkPathLength refuses path-like input that is too long or contains a NUL
// byte, naming the limit and the field instead of returning an OS error.
func checkPathLength(field, value string) error {
	if len(value) > maxPathBytes {
		return badArguments(fmt.Errorf("%s is too long (%d bytes); use at most %d bytes", field, len(value), maxPathBytes))
	}
	if strings.IndexByte(value, 0) >= 0 {
		return badArguments(fmt.Errorf("%s must not contain a NUL byte", field))
	}
	return nil
}

// errNotText refuses content that cannot cross JSON unchanged as text.
var errNotText = errors.New("not UTF-8 text")

func notTextError(path string) error {
	return fmt.Errorf("cannot show %q losslessly: %w (invalid byte or NUL byte); convert it to UTF-8 or use a binary-safe tool", path, errNotText)
}

// Give a recovery request only on failure. A successful read and the tool
// catalog pay no ongoing token cost, and excerpts require a new explicit call.
const columnHint = `For excerpts only, use {"op":"select","name":"columns","path":"FILE","match":"LITERAL","context":64}. Replace FILE and LITERAL.`

// canExcerpt reports whether a column excerpt of path can work.
func (c Config) canExcerpt(path string) bool {
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return false
	}
	defer root.Close()
	if filepath.IsAbs(path) {
		if path, err = filepath.Rel(c.Root, path); err != nil {
			return false
		}
	}
	info, err := root.Stat(path)
	return err == nil && info.Mode().IsRegular() && c.columnHintAllowed(info.Size())
}

// The limits SelectColumns enforces. A recovery call stays inside them and
// says so when the refused request asked for more.
const (
	columnMinWidth     = 1
	columnMaxWidth     = 1024
	columnMaxLiterals  = 8
	columnMaxLiteral   = 256
	columnDefaultWidth = 64
)

// columnCall is one character-excerpt request the server accepts.
type columnCall struct {
	Op      string   `json:"op"`
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Match   string   `json:"match,omitempty"`
	Args    []string `json:"args,omitempty"`
	Context int      `json:"context"`
}

// columnLiterals lists the literals a refused select named, in order. A call
// that set a match and also put the mode word in args without a name leaves
// that word to the server's "columns is a mode" rule: it is a control
// argument, not a literal to search for. A match of columns, or columns among
// the literals of a named columns call, is kept.
func columnLiterals(name, match string, args []string) []string {
	literals := []string{match}
	for _, arg := range args {
		if name == "" && match != "" && arg == "columns" {
			continue
		}
		literals = append(literals, arg)
	}
	return literals
}

// columnCallFor builds a complete select columns call for a refused request.
// literals are the literals the request named, in order, and width the excerpt
// size it asked for. The call keeps every literal and never narrows the
// excerpts: when that cannot be done there is no call. wider says that the
// requested width was below the minimum, so the excerpts are larger.
func (c Config) columnCallFor(path string, literals []string, width *int) (call, wider string) {
	if path == "" || !c.canExcerpt(path) {
		return "", ""
	}
	var kept []string
	seen := make(map[string]bool, len(literals))
	for _, l := range literals {
		// The server requires distinct literals. Searching for a repeat
		// returns the same excerpts, so one copy answers both.
		if l == "" || seen[l] {
			continue
		}
		if !validColumnLiteral(l) {
			return "", ""
		}
		seen[l] = true
		kept = append(kept, l)
	}
	if len(kept) == 0 || len(kept) > columnMaxLiterals {
		return "", ""
	}
	w := columnDefaultWidth
	if width != nil {
		switch {
		case *width > columnMaxWidth:
			return "", ""
		case *width >= columnMinWidth:
			w = *width
		default:
			wider = fmt.Sprintf("Wider than requested, the width must be %d to %d characters", columnMinWidth, columnMaxWidth)
		}
	}
	req := columnCall{Op: "select", Name: "columns", Path: path, Context: w}
	if len(kept) == 1 {
		req.Match = kept[0]
	} else {
		req.Args = kept
	}
	b, err := json.Marshal(req)
	if err != nil { // strings and an int only; JSON cannot refuse them
		return "", ""
	}
	return string(b), wider
}

// validColumnLiteral reports whether a literal can be searched for as written.
func validColumnLiteral(s string) bool {
	return len(s) <= columnMaxLiteral && !strings.ContainsAny(s, "\r\n") && utf8.ValidString(s)
}

// columnOffer phrases a recovery call, saying first when it returns more than
// was asked for.
func columnOffer(call, wider string) string {
	if wider == "" {
		return "Use " + call
	}
	return wider + ": " + call
}

func (c Config) columnHintAllowed(size int64) bool {
	return c.InspectTools && !c.BatchOnly && size <= 2<<20
}

func (c Config) run(ctx context.Context, name, key string, cached bool, l condense.Limits, op operation, decorate func(text string, original int64) string, filterLabel string, private func() bool, back *recovery) (*mcp.CallToolResult, any, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var r cache.Record
	var hit bool
	if cached {
		r, hit = c.Store.Get(key)
	}
	state := "off"
	var err error
	if hit {
		state = "hit"
	} else {
		w := c.Writer(l, c.ForceLog)
		err = op(w)
		text, finishErr := w.FinishChecked()
		if err == nil {
			err = finishErr
		}
		// A lossless writer either produced the whole thing or hit the
		// ceiling. Either way an over-budget result is refused, never
		// silently truncated: the caller narrows the request or raises the
		// limit. Heuristic modes bound themselves and are not re-checked.
		if err == nil && w.Overflowed() {
			err = condense.ErrLosslessCeiling
		}
		if err == nil && !c.Compact && !c.Adaptive && !c.Diagnostics && !fits(text, l) {
			err = inspect.ErrBudget
		}
		if err == nil && decorate != nil {
			text = decorate(text, w.Original)
		}
		r = cache.Record{Text: text, Original: w.Original}
		if cached {
			state = "miss"
			switch {
			case err != nil:
			case holdsCredential(r.Text) || private != nil && private():
				// The cache is plain text on disk. The caller still gets the
				// result unchanged.
				state = "bypass"
			default:
				if e := c.Store.Put(key, r); e != nil {
					log.Printf("cache write skipped: %v", e)
					state = "bypass"
				}
			}
		}
	}
	// Classify before the messages below drop the error's identity.
	kind := failureKind(err)
	if e := analytics.CurrentEvent(ctx); e != nil {
		e.Original += r.Original
		e.Comparable = true
		e.Cache = state
		if filterLabel != "" {
			e.Filter = filterLabel
		}
	}
	text := r.Text
	if back != nil && back.pathHint != "" && (errors.Is(err, inspect.ErrBudget) || errors.Is(err, condense.ErrLosslessCeiling)) {
		text, err = back.pathPreview(l), nil
	} else if err != nil {
		// A refused exact read has no usable prefix. Including it can
		// exhaust the shared batch budget and hide other complete files.
		if back == nil && errors.Is(err, inspect.ErrBudget) {
			const retry = "over budget: retry with match and optional context, or start_line and end_line"
			err = errors.New(retry)
			if c.listing {
				err = errors.New("over budget: retry with match, or read one file")
			}
			// Name the length only when it is the file's own: a listing
			// refuses line ranges, and stripping changes the line numbers.
			if !c.listing && int64(len(text)) == r.Original {
				err = fmt.Errorf("%s. The complete result has %s", retry, lineCount(strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1))
			}
			if c.columnHintAllowed(r.Original) {
				for line := range strings.SplitSeq(text, "\n") {
					if len(line) > l.Chars && utf8.RuneCountInString(line) > l.Chars {
						err = errors.New("A whole line exceeds the budget. " + columnHint)
						break
					}
				}
			}
			text = ""
		} else if back == nil && errors.Is(err, condense.ErrMatchLineBudget) && c.columnHintAllowed(r.Original) {
			err = errors.New("A matching line exceeds the budget. " + columnHint)
		}
		if back != nil && text == "" { // past the lossless ceiling nothing was retained
			text = head(back.body, l)
		}
		if back == nil && errors.Is(err, errNotText) {
			// Earlier chunks may have been valid, but the file cannot be shown
			// unchanged; send only the refusal.
			text = ""
		}
		if back != nil && (errors.Is(err, inspect.ErrBudget) || errors.Is(err, condense.ErrLosslessCeiling)) {
			// The result is only too large, which does not fail the command:
			// show how it ended and the start of its output.
			status := "exit 0; output exceeds the output budget, showing the start"
			if back.runErr != nil {
				status = back.runErr.Error()
			}
			text, err = condense.WithError(errors.New(status), text, l), back.runErr
		} else {
			text = condense.WithError(err, text, l)
		}
		if back != nil {
			if shown, ok := c.wayBack(back, text); ok {
				text = shown
			} else {
				// Only the command's own failure is an error once its
				// output is whole.
				text, err = string(back.body), back.runErr
				if err != nil {
					text = err.Error() + "\n" + text
				}
			}
		}
	}
	if !c.Quiet {
		log.Printf("tool=%s cache=%s original_bytes=%d returned_bytes=%d error=%t", name, state, r.Original, len(text), err != nil)
	}
	if err != nil {
		if back != nil && err == back.runErr {
			kind = failureKind(err) // the command failed, whatever the size
		}
		if e := analytics.CurrentEvent(ctx); e != nil && e.Kind == "" {
			e.Kind = kind
		}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: err != nil}, nil, nil
}

func (c Config) read(ctx context.Context, name string, cached bool, a ReadInput) (_ *mcp.CallToolResult, _ any, err error) {
	defer func() { err = fileError(a.Path, err) }()
	if err := checkPathLength("path", a.Path); err != nil {
		return nil, nil, err
	}
	l, err := c.limitsFor(a.Options)
	if err != nil {
		return nil, nil, err
	}
	radius := 0
	if a.Context != nil {
		radius = *a.Context
		if a.Match == "" || radius < 0 || radius > 20 {
			err := errors.New("read context requires match and a radius from 0 to 20")
			if radius > 20 {
				// Columns counts characters, so it would select something else.
				err = fmt.Errorf("%w, counted in lines", err)
			}
			return nil, nil, badArguments(err)
		}
	}
	if a.Since != nil && (*a.Since == "view" || strings.HasPrefix(*a.Since, viewPrefix) || *a.Since == "delta" || strings.HasPrefix(*a.Since, "delta:")) {
		return c.readView(ctx, name, cached, a, l)
	}
	if a.Since != nil || a.StartLine != nil || a.EndLine != nil {
		if a.Match != "" || cached {
			return nil, nil, badArguments(errors.New("cannot combine match or cached reads with ranges or revisions"))
		}
		c.Limits = l
		if a.Since != nil {
			if !c.InspectTools || c.NoCache || c.BatchOnly || a.StartLine != nil || a.EndLine != nil {
				return nil, nil, badArguments(errors.New("batch revisions require snapshots and no range"))
			}
			return textResult(c.Snapshot(ctx, SnapshotArgs{Path: a.Path, Since: *a.Since}))
		}
		if a.StartLine == nil || a.EndLine == nil || *a.StartLine < 1 || *a.EndLine < *a.StartLine {
			return nil, nil, badArguments(errors.New("require 1 <= start_line <= end_line"))
		}
		return textResult(c.sourceRange(ctx, a.Path, *a.StartLine, *a.EndLine))
	}
	if len(a.Match) > 512 || strings.ContainsAny(a.Match, "\r\n") {
		return nil, nil, badArguments(errors.New("match must be a single line of at most 512 bytes"))
	}
	path := a.Path
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(c.Root, path)
		if err != nil {
			return nil, nil, err
		}
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	info, err := root.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%q is not a regular file or directory", path)
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("unsupported file %q", path)
	}
	if a.regularOnly && info.IsDir() {
		return nil, nil, badArguments(errors.New("expected a regular file"))
	}
	if radius > 0 && info.IsDir() {
		return nil, nil, badArguments(errors.New("match context requires a regular file"))
	}
	if c.Adaptive || c.Diagnostics {
		if info.IsDir() {
			return nil, nil, badArguments(errors.New("adaptive and diagnostic reads require regular files"))
		}
		c.ForceLog = c.ForceLog || isLog(path)
	}
	c.listing = info.IsDir()
	// Hash the same bytes we render. Size and mtime alone miss edits
	// made by tools that preserve timestamps. Never reuse a directory
	// listing, or buffer a large file just to compute its key.
	var input io.Reader = f
	var key string
	cached = cached && !info.IsDir() && info.Size() <= condense.LosslessCeiling
	if cached {
		data, err := io.ReadAll(io.LimitReader(f, condense.LosslessCeiling+1))
		if err != nil {
			return nil, nil, err
		}
		if len(data) > condense.LosslessCeiling {
			cached = false
			input = io.MultiReader(bytes.NewReader(data), f)
		} else {
			input = bytes.NewReader(data)
			key = cache.Key("read-v4", c.Root, path, sha256.Sum256(data), a.Match, l, c.Compact, c.Adaptive, c.Diagnostics, c.ForceLog, c.Radius)
			if radius > 0 {
				key = cache.Key("literal-context-v1", key, radius)
			}
		}
	}
	// Literal searches must return every match with its source position.
	// Summary sampling would silently lose matches in long lines.
	if a.Match != "" {
		c.Compact, c.Adaptive, c.Diagnostics = false, false, false
	}
	lossless := !c.Compact && !c.Adaptive && !c.Diagnostics
	// A match or condensed view can drop what marks a value as a credential,
	// such as the start of a line or of a key block, so those also check the
	// bytes the view was built from.
	var source recall.Scanner
	scanSource := cached && (a.Match != "" || !lossless)
	return c.run(ctx, name, key, cached, l, func(w *condense.Writer) error {
		w.Match = a.Match
		if radius > 0 {
			if err := w.SetMatchContext(radius); err != nil {
				return err
			}
		}
		if info.IsDir() {
			first := true
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				entries, err := f.ReadDir(256)
				for _, entry := range entries {
					label := entry.Name()
					if entry.IsDir() {
						label += "/"
					} else if entry.Type()&os.ModeSymlink != 0 {
						label += "@"
					}
					// Lossless listings join names with newlines and add no
					// trailing one; the heuristic writer keeps its own shape.
					if lossless {
						if !first {
							w.Write([]byte("\n"))
						}
						first = false
						w.Write([]byte(label))
					} else {
						fmt.Fprintln(w, label)
					}
				}
				if err == io.EOF {
					return nil
				}
				if err != nil {
					return err
				}
			}
		}
		buf := make([]byte, 32<<10)
		var carry []byte
		checkText := func(p []byte) error {
			if len(carry) > 0 {
				p = append(carry, p...)
				carry = nil
			}
			for len(p) > 0 {
				r, size := utf8.DecodeRune(p)
				if r == utf8.RuneError && size == 1 {
					if len(p) < utf8.UTFMax && !utf8.FullRune(p) {
						carry = append([]byte(nil), p...)
						return nil
					}
					return notTextError(path)
				}
				if r == 0 {
					return notTextError(path)
				}
				p = p[size:]
			}
			return nil
		}
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := input.Read(buf)
			if n > 0 {
				if terr := checkText(buf[:n]); terr != nil {
					return terr
				}
				w.Write(buf[:n])
				if scanSource {
					source.Write(buf[:n])
				}
			}
			if err == io.EOF {
				if len(carry) > 0 {
					return notTextError(path)
				}
				return nil
			}
			if err != nil {
				return err
			}
		}
	}, nil, "", source.Found, nil)
}

func (c Config) command(ctx context.Context, name string, a ShellInput) (result *mcp.CallToolResult, _ any, _ error) {
	if !c.Shell {
		return nil, nil, badArguments(errors.New("shell execution disabled. Start serve with --allow-shell in a trusted workspace"))
	}
	l, err := c.limitsFor(a.Options)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(a.Command) == "" {
		return nil, nil, badArguments(errors.New("command is required"))
	}
	if err := checkPathLength("command", a.Command); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	timeout := c.Timeout
	if a.Timeout > 0 {
		// The caller asked for more room than the default; the merged tool
		// validates the range (1-600 seconds) before it gets here.
		timeout = a.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Decision order per command: a user or project TOML filter first (an
	// explicit instruction), then an analyzer, then the generic path. A
	// built-in filter does not block an analyzer, because the analyzer keeps
	// every diagnostic while a shipped filter caps lines.
	argv := append([]string{a.Command}, a.Args...)
	if p, ok := run.PlanCommand(argv, c.Filters, c.Root, a.GroupPaths); ok {
		if res, handled := c.analyzedCommand(ctx, name, a, p, l); handled {
			return res, nil, nil
		}
	}
	if c.Filters != nil {
		if d := c.Filters.Decide(effectiveArgv(argv)); d.Filter != nil {
			return c.filteredCommand(ctx, name, a, argv, d.Filter, l)
		}
	}
	cmd := exec.CommandContext(ctx, a.Command, a.Args...)
	cmd.Dir = c.Root
	cmd.WaitDelay = time.Second
	isolate(cmd)
	// The condenser does not stream to the client, so the run is captured in
	// a bounded buffer first. It also feeds the recall entry when the
	// condenser cuts something.
	var buf limitedBuffer
	buf.max = filterBudget
	runErr := runCommand(cmd, &buf)
	defer func() { c.finishShell(ctx, result, &buf, argv, false) }()
	if ctx.Err() != nil {
		runErr = ctx.Err()
	}
	if buf.overflow {
		return c.truncatedResult(ctx, name, "generic", &buf, runErr, l), nil, nil
	}
	back := &recovery{argv: argv, body: buf.bytes(), data: buf.bytes(), runErr: runErr}
	// The context may have expired during the run; the output still counts.
	return c.run(context.WithoutCancel(ctx), name, "", false, l, func(w *condense.Writer) error {
		w.Write(buf.bytes())
		return runErr
	}, c.cutHint(argv, &buf, &runErr), "generic", nil, back)
}

// cutHint appends the recall hint when the generic condenser cut a successful
// run's output. runErr is a pointer because the command may not have run yet.
func (c Config) cutHint(argv []string, buf *limitedBuffer, runErr *error) func(string, int64) string {
	return func(text string, original int64) string {
		raw := buf.bytes()
		if *runErr != nil || buf.overflow || len(raw) == 0 || int64(len(raw)) != original {
			return text
		}
		if int64(len(text)) >= int64(len(raw)) {
			return text // nothing was cut
		}
		hint, stored := c.recallHint(argv, raw, text, exitCode(*runErr))
		if !stored || len(text)+len(hint) >= len(raw) {
			return text
		}
		return text + hint
	}
}

// effectiveArgv mirrors run.effective: it drops leading assignments and
// wrappers so the analyzer sees the command word the registry keys on.
func effectiveArgv(argv []string) []string {
	words, _ := filters.Effective(argv)
	return words
}

// analyzedCommand runs an analyzer's rewritten command and reduces its stream.
// A stream it cannot understand goes through the generic lossless path, so the
// command runs exactly once. handled is false only when nothing was run.
func (c Config) analyzedCommand(ctx context.Context, name string, a ShellInput, p analyze.Plan, l condense.Limits) (result *mcp.CallToolResult, handled bool) {
	runArgv := p.Argv
	// A runner such as vitest writes its report to a file so its console
	// banner cannot corrupt the JSON. The file lives and dies with the call.
	var reportPath string
	if p.ReportFile {
		f, err := os.CreateTemp("", "tokensaver-report-*")
		if err != nil {
			return nil, false
		}
		reportPath = f.Name()
		f.Close()
		defer os.Remove(reportPath)
		runArgv = analyze.SubstituteReport(p.Argv, reportPath)
	}
	cmd := exec.CommandContext(ctx, runArgv[0], runArgv[1:]...)
	cmd.Dir = c.Root
	cmd.WaitDelay = time.Second
	isolate(cmd)
	var buf limitedBuffer
	buf.max = filterBudget
	runErr := runCommand(cmd, &buf)

	ctxErr := ctx.Err()
	if ctxErr != nil {
		runErr = ctxErr
	}
	raw := buf.bytes()
	argv := append([]string{a.Command}, a.Args...)
	// A machine report has no comparable human-output size unless
	// the analyzer reconstructs that output (for example go test).
	injected := !slices.Equal(p.Argv, argv)
	comparable := !injected
	defer func() { c.finishShell(ctx, result, &buf, argv, reportPath != "" || injected) }()
	defer func() {
		if e := analytics.CurrentEvent(ctx); e != nil && !comparable {
			e.Comparable = false
		}
	}()
	if buf.overflow {
		return c.truncatedResult(ctx, name, p.Name, &buf, runErr, l), true
	}
	// unparsed returns what the one run captured. The context may have expired
	// during that run, which must not discard the output.
	unparsed := func() (*mcp.CallToolResult, bool) {
		// A built-in filter applies as it would in the run command, but never
		// judges what a command with an injected flag printed: that is often
		// the tool rejecting the flag.
		var view, label string
		if !injected {
			view, label = c.fallbackView(argv, raw, runErr, l)
		}
		filterName := "generic"
		if view != "" {
			filterName = label
		}
		back := &recovery{argv: argv, body: raw, data: raw, runErr: runErr}
		if view != "" {
			back.body = []byte(view)
		}
		// A fallback view already carries its recall hint.
		var decorate func(string, int64) string
		if view == "" {
			decorate = c.cutHint(argv, &buf, &runErr)
		}
		result, _, _ := c.run(context.WithoutCancel(ctx), name, "", false, l, func(w *condense.Writer) error {
			if view != "" {
				w.Write([]byte(view))
			} else {
				w.Write(raw)
			}
			w.Original = int64(buf.total)
			return runErr
		}, decorate, filterName, nil, back)
		return result, true
	}
	source := raw
	fromReport := false
	if reportPath != "" {
		if b, err := analyze.ReadReport(reportPath); err != nil {
			raw = append([]byte(err.Error()+"\n"), raw...)
			return unparsed()
		} else if len(b) > 0 {
			source, fromReport = b, true
		}
	}
	if len(source) == 0 {
		return unparsed()
	}
	res := p.Reduce(source)
	if strings.TrimSpace(res.Text) == "" {
		// The analyzer claimed the command but could not read its output —
		// typically because an injected flag was rejected. A TOML filter must
		// not judge that error text and report it as clean.
		return unparsed()
	}
	// Full is the analyzer's faithful reconstruction when it has one; else the
	// captured bytes are both the reconstruction and the recall source.
	full := res.Full
	comparable = comparable || full != ""
	// machine marks captured bytes that are a document the caller never asked
	// for, so they are recalled but never returned.
	machine := injected && reportPath == "" && full == ""
	if full == "" {
		full = string(raw)
	}
	// The report file dies with the call, so the recall entry keeps it, along
	// with what the command printed.
	recallSource := full
	if fromReport && res.Full == "" {
		recallSource = analyze.ReportSource(source, raw)
	}
	back := &recovery{argv: argv, data: []byte(recallSource), runErr: runErr}
	// The context may have expired during the run; the output still counts.
	result, _, _ = c.run(context.WithoutCancel(ctx), name, "", false, l, func(w *condense.Writer) error {
		out := res.Text
		if fromReport {
			out = analyze.ReportSummary(res, raw)
		}
		if code := exitCode(runErr); res.NoFindings && code != 0 {
			// The command failed although the report holds nothing.
			out = strings.TrimSuffix(string(raw), "\n") + exitLine(code)
		} else if machine {
			out = c.machineView(p.Name, a, res, raw, exitCode(runErr))
		} else if code := exitCode(runErr); injected && res.Clean && code != 0 {
			// The command failed for a reason the report does not hold.
			out = strings.TrimSuffix(full, "\n") + exitLine(code)
		} else if guard.Hides([]byte(full), []byte(out)) {
			if fromReport {
				out = analyze.ReportView(res, full, exitLine(code), code)
			} else {
				out = full
			}
		} else if !fromReport && (out == full || len(out) >= len(full)) {
			out = full
		} else {
			// Offer the way back when the reducer declared a cut or the bytes
			// shrank — the same superset the run path uses, so a cut can never
			// go undisclosed.
			hinted := false
			if res.Cut || len(out) < len(recallSource) {
				if hint, stored := c.recallHint(argv, []byte(recallSource), out, exitCode(runErr)); stored && len(out)+len(hint) < len(recallSource) {
					if runErr == nil && strings.HasPrefix(out, guard.PathsHeader) && !buf.cut {
						back.pathHint = hint
					}
					out, hinted = out+hint, true
				}
			}
			// Without a hint the reduced view may not leave the server.
			if !hinted && fromReport {
				out = analyze.ReportView(res, full, exitLine(exitCode(runErr)), exitCode(runErr))
			} else if !hinted {
				out = full
			}
		}
		// A report of a run that was cut short must say so.
		if code := exitCode(runErr); code != 0 && !strings.HasSuffix(out, exitLine(code)) {
			out = strings.TrimSuffix(out, "\n") + exitLine(code)
		}
		if ctxErr != nil {
			out = ctxErr.Error() + "\n" + out
		}
		back.body = []byte(out)
		_, werr := w.Write(back.body)
		w.Original = int64(len(full))
		return werr
	}, nil, p.Name, nil, back)
	// The view already says what failed, so only the flag is added.
	result.IsError = result.IsError || runErr != nil
	classify(ctx, runErr)
	return result, true
}

// smallOutput is the size up to which the run command leaves output as it is.
const smallOutput = 512

// fallbackView is the built-in filter's view of output an analyzer could not
// read, under the run command's rules: the view must be smaller than the raw
// output, keep a failure visible and come with a recall hint. It returns an
// empty view when the raw output has to go through instead.
func (c Config) fallbackView(argv []string, raw []byte, runErr error, l condense.Limits) (view, filter string) {
	if c.Filters == nil || len(raw) <= smallOutput {
		return "", ""
	}
	d := c.Filters.Decide(effectiveArgv(argv))
	if d.Filter == nil {
		return "", ""
	}
	code := exitCode(runErr)
	out, err := applyFilter(d.Filter, string(raw), code)
	// If the output alone is too large, it cannot fit with a recall hint.
	// Skip the diagnostic scan and avoid saving an unused copy of the log.
	if err != nil || len(out) >= len(raw) || !fits(out, l) || strings.TrimSpace(out) == "" || guard.Hides(raw, []byte(out)) {
		return "", ""
	}
	hint, stored := c.recallHint(argv, raw, out, code)
	if !stored || len(out)+len(hint) >= len(raw) {
		return "", ""
	}
	out += hint
	// An over-budget result is clipped, which would take the hint with it.
	shown := out
	if runErr != nil {
		shown = runErr.Error() + "\n" + out
	}
	if !fits(shown, l) {
		return "", ""
	}
	return out, d.Filter.Name
}

// runCommand runs cmd with its combined output in buf, reading it as the run
// command does: a grandchild that still holds the pipe after the command
// exited does not fail it, and buf.cut records that reading stopped early.
func runCommand(cmd *exec.Cmd, buf *limitedBuffer) error {
	defer proc.Release(cmd)
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = w, w
	err = cmd.Start()
	w.Close() // the child owns the write end now
	if err != nil {
		r.Close()
		return err
	}
	if err := proc.Attach(cmd); err != nil {
		log.Printf("job attach failed: %v", err)
	}
	var waitErr error
	exited := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	buf.cut = proc.Drain(r, exited, buf)
	<-exited
	return waitErr
}

// discloseCut says in the result that reading stopped early. It goes after the
// reduced or clipped text, so no budget removes it.
func discloseCut(res *mcp.CallToolResult, buf *limitedBuffer) {
	if res == nil || !buf.cut {
		return
	}
	if t, ok := res.Content[0].(*mcp.TextContent); ok {
		t.Text = strings.TrimSuffix(t.Text, "\n") + "\n" + proc.CutNotice
	}
}

// machineView is the reducer's text for a machine document. The recall hint is
// added only when the document was stored and the hint fits; without it the
// view lists the findings unfolded.
func (c Config) machineView(name string, a ShellInput, res analyze.Result, raw []byte, code int) string {
	out := analyze.MachineView(name, res, raw, false)
	var exit string
	if code != 0 {
		exit = exitLine(code)
	}
	if res.Cut || len(out) < len(raw) {
		if hint, stored := c.recallHint(append([]string{a.Command}, a.Args...), raw, out, code); stored && len(out)+len(hint)+len(exit) < len(raw) {
			return out + hint + exit
		}
	}
	return analyze.MachineView(name, res, raw, true) + exit
}

func exitLine(code int) string { return fmt.Sprintf("\ntokensaver: exit %d", code) }

// filterBudget bounds the raw capture of a shell command. Beyond it only the
// head and the last tailBudget bytes are kept and the result says so, see
// truncatedResult.
const (
	filterBudget = 10 << 20
	tailBudget   = 1 << 20
)

// truncatedResult reports a run that printed more than the capture budget: the
// start and the end of the output within the limits, a notice that the middle
// is gone and how the command ended. There is no recall entry, as the output is
// incomplete.
func (c Config) truncatedResult(ctx context.Context, name, label string, buf *limitedBuffer, runErr error, l condense.Limits) *mcp.CallToolResult {
	status := "exit 0"
	if runErr != nil {
		status = runErr.Error()
		if ctx.Err() == nil {
			status = fmt.Sprintf("exit %d", exitCode(runErr))
		}
	}
	// The notice and the omission marker take their share of both budgets.
	const noticeRoom = 200
	lines, chars := max(l.Lines-2, 0), max(l.Chars-noticeRoom, 0)
	captured := buf.buf.String()
	first := excerpt(captured[:min(len(captured), 4*l.Chars)], l, lines-lines/2, chars-chars/2, false)
	tail := buf.tail[max(0, len(buf.tail)-min(tailBudget, 4*l.Chars)):]
	last := excerpt(string(tail), l, lines/2, chars/2, true)
	text := fmt.Sprintf("tokensaver: %s; output truncated at the %d MiB capture limit: showing the first %d and last %d of %d bytes, the middle was not kept\n%s\n… omitted …\n%s",
		status, buf.max>>20, len(first), len(last), buf.total, first, last)
	if e := analytics.CurrentEvent(ctx); e != nil {
		e.Original += int64(buf.total)
		e.Comparable = true
		e.Cache = "off"
		e.Filter = label
	}
	classify(ctx, runErr)
	if !c.Quiet {
		log.Printf("tool=%s cache=off original_bytes=%d returned_bytes=%d error=%t", name, buf.total, len(text), runErr != nil)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: runErr != nil}
}

// head is the start of body, enough to fill the character budget, rendered as
// the lossless writer renders it.
func head(body []byte, l condense.Limits) string {
	w := condense.Alloc("", l)
	// Four bytes per character is the widest UTF-8 gets.
	w.Write(body[:min(len(body), 4*l.Chars)])
	return strings.ToValidUTF8(w.Finish(), "")
}

// excerpt renders body and keeps at most lines lines and chars characters of
// it, from the start or, when fromEnd is set, from the end.
func excerpt(body string, l condense.Limits, lines, chars int, fromEnd bool) string {
	// head bounds its input, so the end of body needs its whole length.
	l.Chars = max(l.Chars, len(body))
	all := strings.Split(strings.TrimSuffix(head([]byte(body), l), "\n"), "\n")
	n := min(len(all), lines)
	if fromEnd {
		all = all[len(all)-n:]
	} else {
		all = all[:n]
	}
	r := []rune(strings.Join(all, "\n"))
	if len(r) <= chars {
		return string(r)
	}
	if fromEnd {
		return string(r[len(r)-chars:])
	}
	return string(r[:chars])
}

// filteredCommand runs argv, applies one TOML filter to the combined output
// and reports the smaller of the two, with a recall hint when output was cut.
// It never prints more than the raw output: when the filter fails, panics or
// does not shrink the output, the raw bytes go through the generic condenser.
func (c Config) filteredCommand(ctx context.Context, name string, a ShellInput, argv []string, entry *filters.Entry, l condense.Limits) (result *mcp.CallToolResult, _ any, _ error) {
	cmd := exec.CommandContext(ctx, a.Command, a.Args...)
	cmd.Dir = c.Root
	cmd.WaitDelay = time.Second
	isolate(cmd)
	var buf limitedBuffer
	buf.max = filterBudget
	runErr := runCommand(cmd, &buf)
	defer func() { c.finishShell(ctx, result, &buf, argv, false) }()
	ctxErr := ctx.Err()
	if ctxErr != nil {
		runErr = ctxErr
	}
	if buf.overflow {
		return c.truncatedResult(ctx, name, entry.Name, &buf, runErr, l), nil, nil
	}
	back := &recovery{argv: argv, runErr: runErr}
	// The context may have expired during the run; the output still counts.
	return c.run(context.WithoutCancel(ctx), name, "", false, l, func(w *condense.Writer) error {
		raw := buf.bytes()
		back.body, back.data = raw, raw
		if runErr == nil && len(raw) > 0 {
			out, ferr := applyFilter(entry, string(raw), exitCode(runErr))
			if ferr == nil && len(out) < len(raw) && strings.TrimSpace(out) != "" && !guard.Hides(raw, []byte(out)) {
				hint, stored := c.recallHint(argv, raw, out, exitCode(runErr))
				// A cut view leaves the server only with its hint.
				if stored && len(out)+len(hint) < len(raw) {
					back.body = []byte(out + hint)
					_, werr := w.Write(back.body)
					w.Original = int64(len(raw))
					return werr
				}
			}
		}
		// The filter did not help, gave no way back or the command failed:
		// the bytes go through the generic condenser.
		_, werr := w.Write(raw)
		if werr != nil {
			return werr
		}
		w.Original = int64(buf.total)
		// A failed command is reported as failed, as on the unfiltered path.
		return runErr
	}, nil, entry.Name, nil, back)
}

// recallHint stores raw output and returns the hint line pointing at it. The
// hint names how much was cut, per recall.CutNote. A store error disables the
// hint; it never fails the command.
func (c Config) recallHint(argv []string, raw []byte, out string, exit int) (string, bool) {
	if c.Recall.Dir == "" {
		return "", false
	}
	id, err := c.Recall.Save(recall.Entry{Command: argv, Dir: c.Root, Exit: exit}, raw)
	if err != nil {
		return "", false
	}
	if c.check != nil {
		c.check.recallID = id
	}
	return "\n" + recall.CutNote(raw, []byte(out)) + id, true
}

// exitCode maps a command error to the child's exit status, matching the
// shell convention: 128 plus the signal number for signals, 1 otherwise.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if code := ee.ExitCode(); code >= 0 {
			return code
		}
		if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
			return 128 + int(st.Signal())
		}
		return 1
	}
	return 1
}

// limitedBuffer captures at most filterBudget bytes. Past the budget it
// keeps what it has, reports overflow and counts the discarded rest, so the
// caller can still condense a head sample of a huge stream.
type limitedBuffer struct {
	buf      strings.Builder
	max      int
	total    int
	overflow bool
	// tail holds at least the last tailBudget bytes written.
	tail []byte
	// cut is true when reading stopped while the pipe was still held open.
	cut bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.total += len(p)
	b.tail = append(b.tail, p[max(0, len(p)-tailBudget):]...)
	if len(b.tail) > 2*tailBudget {
		b.tail = b.tail[:copy(b.tail, b.tail[len(b.tail)-tailBudget:])]
	}
	if !b.overflow && b.buf.Len()+len(p) <= b.max {
		b.buf.Write(p)
	} else {
		b.overflow = true
	}
	return len(p), nil
}

func (b *limitedBuffer) bytes() []byte {
	if b.overflow {
		return nil
	}
	return []byte(b.buf.String())
}

// applyFilter is a variable so tests can inject failures and panics. A
// panic is recovered and reported as an error, never propagated.
var applyFilter = func(e *filters.Entry, raw string, exit int) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("filter panicked: %v", r)
		}
	}()
	return e.ApplyStatus(raw, exit), nil
}

// Server builds the MCP server with the tools enabled by the config.
func (c Config) Server() *mcp.Server {
	if c.Focus {
		c.InspectTools, c.NoCache = true, true
		c.Shell, c.BatchOnly, c.Limits.Strip = false, false, false
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "tokensaver", Version: version.Version}, nil)
	slots := make(chan struct{}, 4)
	var ops []string
	// Added first, so it runs closest to the SDK: measurement sees the reply
	// with its replacement call, and probes are not recorded.
	s.AddReceivingMiddleware(c.recovery(func() []string { return ops }))
	if !c.NoMeasure {
		// The workspace bridge forwards to a server that measures; measuring
		// here as well would record every bridged call twice.
		s.AddReceivingMiddleware(c.measure(newSessionLogs()))
	}
	ops = c.registerCondense(s, slots)
	// Added last, so it runs first: labels and repeat keys see the repaired
	// arguments.
	s.AddReceivingMiddleware(c.repair(ops))
	return s
}
