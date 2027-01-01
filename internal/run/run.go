// Package run executes a command and renders its output for the agent without
// growing ordinary output. Explicit rechecks add a status header. The generic path
// preserves the captured bytes unless the caller opts into stripping or
// packing. A matched TOML filter is an explicit, user-approved transformation
// for a known command, so it may cut lines; when it does, the full output
// stays retrievable through the recall store and the child's exit code always
// passes through.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tokensaver/internal/analyze"
	"tokensaver/internal/condense"
	"tokensaver/internal/evidence"
	"tokensaver/internal/filters"
	"tokensaver/internal/guard"
	"tokensaver/internal/proc"
	"tokensaver/internal/recall"
)

// rawThreshold keeps small outputs exactly as they are; a condensed version
// could not pay for the hint line anyway.
const rawThreshold = 512

// Options configures one run.
type Options struct {
	// Stdout receives the child's condensed or raw output.
	Stdout io.Writer
	// Stderr receives failure messages and verbose metrics only.
	Stderr io.Writer
	// Stdin is inherited by the child. Nil means the parent's stdin.
	Stdin *os.File
	// Registry selects a filter. Nil means only the embedded filters.
	Registry *filters.Registry
	// Limits bound the generic condenser. TOKENSAVER_MAX_CHARS and
	// TOKENSAVER_MAX_LINES override them.
	Limits condense.Limits
	// Store keeps the raw output. The zero value disables recall.
	Store recall.Store
	// Pass forces raw passthrough: the child's output reaches stdout
	// unchanged and nothing is stored. Still tracked in analytics.
	Pass bool
	// Pack enables exact grouping of repeated console rows when this is
	// substantially smaller than the usual view. It does not change argv.
	Pack bool
	// GroupPaths opts into directory grouping for rg --files and git ls-files.
	GroupPaths bool
	// Templates additionally permits shared reports and mixed counters.
	Templates bool
	// Check requests an explicit comparison with a caller-held command view.
	// It always executes the command. Ordinary run never adds a header.
	Check CheckRequest
}

// Summary reports what happened, without any command text or output.
type Summary struct {
	// Exit is the child's exit code, or 128 plus the signal number.
	Exit int
	// Original is the raw output size in bytes.
	Original int64
	// Returned is the size of everything run printed to stdout.
	Returned int64
	// Filter is the filter name, "generic", or "" when output passed through.
	Filter string
	// Comparable is true when the child ran and both sizes were measured.
	Comparable bool
	// Failed is true when the child exited nonzero or was killed.
	Failed bool
	// Stored is true when the recall store holds the raw output.
	Stored bool
	// Guarded is true when the no-loss guard replaced a reduction with the
	// raw output because the reduction hid a diagnostic.
	Guarded bool
	// ID identifies the recall entry when Stored.
	ID string
	// Micros covers the child's whole lifetime.
	Micros int64
	// Evidence is the completeness of what this run printed, derived from the
	// fields above rather than tracked twice.
	Evidence evidence.Status
}

// applyEntry is a package variable so tests can inject a failing or
// panicking filter.
var applyEntry = func(e *filters.Entry, raw string, exit int) (string, error) {
	return e.ApplyStatus(raw, exit), nil
}

// Command executes argv, condenses its combined output and prints the result.
// The error is non-nil only for misuse such as an empty command; every child
// and filter failure is reported through the summary instead.
func Command(ctx context.Context, argv []string, o Options) (Summary, error) {
	var s Summary
	if len(argv) == 0 {
		return s, errors.New("no command")
	}
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	if o.Stdin == nil {
		o.Stdin = os.Stdin
	}
	if o.Registry == nil {
		o.Registry = filters.BuiltinRegistry()
	}
	var checkRoot string
	if o.Check.Since != "" {
		if err := o.Check.Validate(); err != nil {
			return s, err
		}
		if o.Pass || strings.EqualFold(os.Getenv("TOKENSAVER_RUN"), "off") || streaming(argv) {
			return s, errors.New("recheck needs a non-streaming command with run enabled")
		}
		var err error
		checkRoot, err = os.Getwd()
		if err != nil {
			return s, err
		}
	}
	start := time.Now()

	path, code := lookPath(o.Stderr, argv[0])
	if code != 0 {
		s.Exit, s.Failed = code, true
		o.report(s)
		return s, nil
	}
	// At a terminal only an explicit recheck asks for a structured response.
	pass := o.Pass || strings.EqualFold(os.Getenv("TOKENSAVER_RUN"), "off") || (o.Check.Since == "" && isTerminal(o.Stdout)) || streaming(argv)
	// An analyzer may rewrite the command (for example "go test -v" to
	// "go test -json -v") so its output parses as a structured stream. The
	// rewrite never applies to a passthrough run, because a human or a bypass
	// asked for the command as written.
	// Decision order per command: a user or project TOML filter first (an
	// explicit instruction), then an analyzer (a structural reduction that
	// keeps every diagnostic, unlike a shipped filter's line cap), then the
	// generic lossless path. A built-in filter therefore does not block an
	// analyzer: the shipped gcc filter caps output at 50 lines and would drop
	// most of a hundred-diagnostic flood, while the analyzer keeps all of them.
	runArgv, plan := argv, analyze.Plan{}
	rewritten := false
	if !pass && !o.Check.RawLines {
		if p, ok := PlanCommand(argv, o.Registry, "", o.GroupPaths); ok {
			runArgv, plan = p.Argv, p
		}
	}
	// An analyzer may ask the command to write its machine-readable report to
	// a file the console output cannot corrupt. The file lives and dies with
	// the run; when it cannot be created the analyzer is dropped rather than
	// run with a literal placeholder in its argv.
	var reportPath string
	if plan.ReportFile {
		if f, err := os.CreateTemp("", "tokensaver-report-*"); err == nil {
			reportPath = f.Name()
			f.Close()
			defer os.Remove(reportPath)
			runArgv = analyze.SubstituteReport(runArgv, reportPath)
		} else {
			runArgv, plan = argv, analyze.Plan{}
		}
	}
	rewritten = !equalArgs(runArgv, argv)
	stdout := &lineWriter{w: o.Stdout}
	o.Stdout = stdout
	var fallback overflowWriter
	if o.Check.Since != "" {
		fallback.dst = stdout
		o.Stdout = &fallback
	}
	raw, overflow, err := capture(ctx, path, runArgv, o, pass)
	o.Stdout = stdout
	s.Micros = time.Since(start).Microseconds()
	if err != nil {
		var sf *startFailure
		if errors.As(err, &sf) {
			s.Exit, s.Failed = 126, true
			o.report(s)
			return s, nil
		}
		return s, err
	}
	s.Original = raw.total
	s.Exit, s.Failed = exitCode(raw.exitErr)
	s.Comparable = !rewritten

	if pass || overflow {
		// Beyond the memory budget nothing is kept or condensed; with the
		// kill switch or a human terminal the raw output is the whole point.
		s.Returned = s.Original + int64(fallback.prefix)
	} else if o.Check.Since != "" {
		s, err = o.finishCheck(argv, plan, raw, reportPath, rewritten, s, checkRoot, ctx.Err() == nil)
		if err != nil {
			return s, err
		}
	} else {
		s = o.finish(argv, plan, raw, reportPath, rewritten, s)
	}
	if raw.cut {
		// Said even when it makes the result longer than the raw output:
		// what is missing must not look like it never happened.
		note := proc.CutNotice
		if stdout.open {
			note = "\n" + note
		}
		io.WriteString(o.Stdout, note)
		s.Returned += int64(len(note))
	}
	o.report(s)
	return s, nil
}

// Replay renders an already captured, non-streaming command through the
// production output path. The capture must be from the planned invocation
// (including injected flags). Separate report files cannot be replayed here.
func (o Options) Replay(argv []string, data []byte, exit int) (Summary, error) {
	if len(argv) == 0 || o.Stdout == nil || len(data) > recall.MaxBytes || streaming(argv) || o.Check.Since != "" {
		return Summary{}, errors.New("expected a bounded command capture and an output writer")
	}
	if o.Registry == nil {
		o.Registry = filters.BuiltinRegistry()
	}
	p, ok := PlanCommand(argv, o.Registry, "", o.GroupPaths)
	if p.ReportFile {
		return Summary{}, errors.New("capture requires a report file")
	}
	rewritten := ok && !equalArgs(p.Argv, argv)
	raw := rawOutput{buf: *bytes.NewBuffer(data), total: int64(len(data))}
	s := Summary{Original: raw.total, Comparable: !rewritten, Exit: exit, Failed: exit != 0}
	return o.finish(argv, p, raw, "", rewritten, s), nil
}

// PlanCommand applies filter precedence and rewrites only the effective
// command. The executable wrappers and their options remain part of argv.
func PlanCommand(argv []string, registry *filters.Registry, root string, groupPaths bool) (analyze.Plan, bool) {
	words, first := filters.Effective(argv)
	if registry != nil {
		if entry := registry.Decide(words).Filter; entry != nil && entry.UserDefined() {
			return analyze.Plan{}, false
		}
	}
	if analyze.HasReportToken(argv) {
		return analyze.Plan{}, false
	}
	p, ok := analyze.Analyze(words)
	if !ok && groupPaths {
		// Keep explicit path listings separate from the hook's decision
		// about which commands to wrap.
		p, ok = analyze.PathListing(words)
	}
	if !ok {
		return analyze.Plan{}, false
	}
	if p.InDir != nil && root != "" {
		p.Reduce = p.InDir(root)
	}
	p.Argv = append(append([]string(nil), argv[:first]...), p.Argv...)
	return p, true
}

// streaming reports whether the command's output is a session rather than a
// result: follow flags, watch loops, attached compose and dev-server
// scripts. Buffering such a command would starve the reader until it exits,
// so it passes through raw, the same decision the hook's policy makes.
func streaming(argv []string) bool {
	words, _ := filters.Effective(argv)
	if len(words) == 0 {
		return false
	}
	name := words[0]
	if name == "watch" {
		return true
	}
	for i, a := range words {
		if a == "-f" || a == "--follow" {
			// "-f" means follow for tail and for "logs"; everywhere else it
			// is a file or force flag ("compose -f f.yml", "npm i -f").
			if name == "tail" || name == "journalctl" {
				return true
			}
			if name == "docker" || name == "kubectl" {
				for _, w := range words[1:i] {
					if w == "logs" {
						return true
					}
					if !strings.HasPrefix(w, "-") {
						break
					}
				}
			}
		}
		if i > 0 && name == "docker" && a == "up" {
			for _, w := range words[1:i] {
				if w == "compose" {
					if !containsArg(words, "-d") && !containsArg(words, "--detach") {
						return true
					}
				}
			}
		}
	}
	if (name == "npm" || name == "yarn" || name == "pnpm") && len(words) >= 2 {
		script := ""
		switch {
		case words[1] == "run" && len(words) >= 3:
			script = words[2]
		case words[1] == "start" || words[1] == "dev":
			script = words[1]
		}
		switch script {
		case "dev", "start", "serve", "watch":
			return true
		}
	}
	return false
}

func containsArg(words []string, want string) bool {
	for _, w := range words {
		if w == want {
			return true
		}
	}
	return false
}

// lookPath resolves the command and prints a shell-style message, mirroring
// how a shell reports the same failure.
func lookPath(stderr io.Writer, name string) (string, int) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, 0
	}
	var e *exec.Error
	if errors.As(err, &e) {
		switch {
		case errors.Is(e.Err, exec.ErrNotFound) || errors.Is(e.Err, exec.ErrDot) || errors.Is(e.Err, fs.ErrNotExist):
			// A bare name misses PATH; a path with a slash misses the file.
			if strings.ContainsRune(name, '/') {
				fmt.Fprintf(stderr, "tokensaver run: %s: No such file or directory\n", name)
			} else {
				fmt.Fprintf(stderr, "tokensaver run: %s: command not found\n", name)
			}
			return "", 127
		}
	}
	fmt.Fprintf(stderr, "tokensaver run: %s: Permission denied\n", name)
	return "", 126
}

type startFailure struct{ err error }

func (f *startFailure) Error() string { return f.err.Error() }

// capture runs the child with merged stdout and stderr. Both child streams
// share one pipe descriptor, so their relative order is preserved. Output is
// buffered up to the recall limit; beyond it, and for raw passthrough, bytes
// stream straight to the caller and nothing is kept.
//
// The read loop ends with the child, not with the pipe: a daemonized
// grandchild that inherited the pipe would otherwise hold it open forever
// after the command itself finished. proc.Drain bounds that wait, and the
// result says when it stopped before the pipe closed.
func capture(ctx context.Context, path string, argv []string, o Options, pass bool) (rawOutput, bool, error) {
	cmd := exec.CommandContext(ctx, path, argv[1:]...)
	proc.Group(cmd)
	defer proc.Release(cmd)
	cmd.Stdin = o.Stdin
	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		return rawOutput{}, false, err
	}
	cmd.Stdout, cmd.Stderr = pipeW, pipeW
	if err := cmd.Start(); err != nil {
		pipeR.Close()
		pipeW.Close()
		fmt.Fprintf(o.Stderr, "tokensaver run: %s: %v\n", argv[0], err)
		return rawOutput{}, false, &startFailure{err}
	}
	// The child owns the write end now.
	pipeW.Close()
	if err := proc.Attach(cmd); err != nil && os.Getenv("TOKENSAVER_VERBOSE") == "1" {
		fmt.Fprintf(o.Stderr, "tokensaver run: job attach failed: %v (process tree not covered)\n", err)
	}

	waitDone := make(chan error, 1)
	childExited := make(chan struct{})
	go func() {
		waitDone <- cmd.Wait()
		close(childExited)
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case sig := <-signals:
				proc.Signal(cmd, sig)
				// A child that ignores a forwarded signal is killed after a
				// grace period; tokensaver must not outlive its caller. The
				// timer is disarmed the moment Wait reaps the child, so a
				// reused process group is never killed.
				go escalate(cmd, childExited)
			case <-done:
				return
			}
		}
	}()

	sink := &captureSink{stdout: o.Stdout, overflow: pass}
	cut := proc.Drain(pipeR, childExited, sink)
	out := sink.out
	out.cut = cut
	// A nonzero exit is a normal outcome, not an error of run itself.
	out.exitErr = <-waitDone
	return out, sink.overflow, nil
}

// captureSink buffers output up to the recall limit and streams it beyond
// that, or from the start for a raw passthrough.
type captureSink struct {
	out      rawOutput
	stdout   io.Writer
	overflow bool
}

func (c *captureSink) Write(p []byte) (int, error) {
	c.out.total += int64(len(p))
	if c.overflow {
		// Raw passthrough: nothing is stored, no hint is printed.
		c.stdout.Write(p)
	} else {
		c.out.buf.Write(p)
		if c.out.buf.Len() > recall.MaxBytes {
			c.overflow = true
			c.stdout.Write(c.out.buf.Bytes())
			c.out.buf.Reset()
		}
	}
	return len(p), nil
}

// killProcess terminates the child's process group. It is a variable so
// tests can observe the escalation path.
var killProcess = func(cmd *exec.Cmd) { _ = proc.Kill(cmd) }

// escalate kills the child group if it is still running five seconds after
// a forwarded signal. The timer is disarmed when done closes.
func escalate(cmd *exec.Cmd, done <-chan struct{}) {
	select {
	case <-time.After(5 * time.Second):
		killProcess(cmd)
	case <-done:
	}
}

// rawOutput is the buffered output of a child that stayed within the budget,
// plus the total size seen so far.
type rawOutput struct {
	buf     bytes.Buffer
	total   int64
	exitErr error
	// cut is true when reading stopped while the pipe was still held open.
	cut bool
}

// lineWriter remembers whether the output so far ends a line.
type lineWriter struct {
	w    io.Writer
	open bool
}

func (l *lineWriter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		l.open = p[len(p)-1] != '\n'
	}
	return l.w.Write(p)
}

func exitCode(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), true
		}
		return ee.ExitCode(), true
	}
	return 1, true
}

// finish condenses the raw output, stores it, applies the never-worse guard,
// prints the result and records the completeness contract for the outcome.
func (o Options) finish(argv []string, plan analyze.Plan, raw rawOutput, reportPath string, rewritten bool, s Summary) Summary {
	s = o.finishInner(argv, plan, raw, reportPath, rewritten, s)
	s.Evidence = summarize(s)
	return s
}

// summarize adapts the runner's own summary to the completeness contract: the
// summary already knows the sizes, the path and whether the raw output is
// stored, so the status is derived rather than tracked twice.
func summarize(s Summary) evidence.Status {
	st := evidence.Status{
		OriginalBytes: s.Original,
		ReturnedBytes: s.Returned,
		Recoverable:   s.Stored,
	}
	switch s.Filter {
	case "", "generic", "pack":
		st.Class = evidence.Lossless
	default:
		st.Class = evidence.EvidencePreserving
	}
	// Pack is reversible grouping and passthrough keeps the bytes, so neither
	// is a cut. Any other named path that printed fewer bytes than the
	// original omitted something.
	st.Truncated = s.Original > 0 && s.Returned < s.Original && s.Filter != "" && s.Filter != "pack"
	st.Complete = !st.Truncated
	st.Exact = st.Complete && st.Class == evidence.Lossless && s.Original > 0 && s.Returned == s.Original
	return st
}

func (o Options) finishInner(argv []string, plan analyze.Plan, raw rawOutput, reportPath string, rewritten bool, s Summary) Summary {
	// The small-output escape does not apply when the analyzer reads a report
	// file: the console output may be tiny (vitest prints little on success)
	// while the report carries every test's result.
	// Neither does it apply when a flag was injected: the console bytes are
	// then in a format the reader did not ask for.
	o.Pack = o.Pack && !o.Pass && !rewritten && !raw.cut && reportPath == "" && o.Store.Dir != ""
	injected := rewritten && plan.Reduce != nil
	small := reportPath == "" && len(raw.buf.Bytes()) <= rawThreshold
	if small && !injected {
		return o.passthrough(raw.buf.Bytes(), s)
	}
	// An analyzer that recognized the command replaces the raw bytes with the
	// text the command itself would have printed, reconstructed from its
	// machine-readable stream. The recall entry and the never-worse guard then
	// work on that faithful text, so the reduction can never hide a byte the
	// reader could have seen.
	if plan.Reduce != nil {
		source := raw.buf.Bytes()
		fromReport := false
		if reportPath != "" {
			if b, err := analyze.ReadReport(reportPath); err != nil {
				return o.passthrough(append([]byte(err.Error()+"\n"), source...), s)
			} else if len(b) > 0 {
				source, fromReport = b, true
			}
		}
		if res := plan.Reduce(source); strings.TrimSpace(res.Text) != "" {
			s.Filter = plan.Name
			if res.NoFindings && s.Exit != 0 {
				// The command failed although the report holds nothing.
				return o.failed(raw.buf.Bytes(), s)
			}
			// Full is the analyzer's faithful reconstruction when it has one
			// (go test), otherwise the captured bytes are the recall source.
			full := res.Full
			if full != "" {
				s.Original = int64(len(full))
				s.Comparable = true
			}
			if full == "" {
				if injected && reportPath == "" {
					return o.emitMachine(argv, raw.buf.Bytes(), plan.Name, res, s)
				}
				full = raw.buf.String()
			}
			if injected && res.Clean && s.Exit != 0 {
				// The command failed for a reason the report does not hold.
				return o.failed([]byte(full), s)
			}
			if fromReport && res.Full == "" {
				return o.emitReport(argv, source, raw.buf.Bytes(), res, s)
			}
			if o.Pack {
				if body, ok := o.packedConsole([]byte(full), []byte(res.Text), plan.Name); ok {
					s.Filter = "pack"
					return o.emit(argv, []byte(full), body, true, s)
				}
			}
			return o.emit(argv, []byte(full), []byte(res.Text), res.Cut, s)
		}
		// The analyzer rewrote the command but could not read what came back,
		// which is what a tool prints when it rejects an injected flag. A TOML
		// filter must not judge that error text and call the crash a clean
		// run, so it is skipped below. The lossless generic path still
		// applies: it keeps every line.
		if injected && reportPath == "" && s.Exit != 0 && !guard.HasDiagnostic(raw.buf.Bytes()) {
			// An empty report on a failed run must not read as clean.
			return o.failed(raw.buf.Bytes(), s)
		}
		if small {
			return o.passthrough(raw.buf.Bytes(), s)
		}
	}
	decide := o.Registry.Decide(effective(argv))
	if o.Pack && decide.Unclassified {
		if body, ok := o.packedConsole(raw.buf.Bytes(), raw.buf.Bytes(), ""); ok {
			s.Filter = "pack"
			return o.emit(argv, raw.buf.Bytes(), body, true, s)
		}
	}
	if !decide.Wrap || (rewritten && decide.Filter != nil) {
		return o.passthrough(raw.buf.Bytes(), s)
	}
	s.Filter = filterName(decide)

	candidate, ok := o.condense(decide, raw.buf.Bytes(), s.Exit)
	if o.Pack && ok && (decide.Filter == nil || !decide.Filter.UserDefined()) {
		if body, packed := o.packedConsole(raw.buf.Bytes(), candidate, ""); packed {
			s.Filter = "pack"
			return o.emit(argv, raw.buf.Bytes(), body, true, s)
		}
	}
	if !ok || len(candidate) >= raw.buf.Len() {
		// The filter failed or could not beat the raw output.
		return o.passthrough(raw.buf.Bytes(), s)
	}
	if decide.Filter == nil {
		// Only an explicit noise-stripping request can shorten this view.
		result := terminate(candidate)
		o.Stdout.Write(result)
		s.Returned = int64(len(result))
		return s
	}
	// A TOML filter is an explicit transformation whose author declared the
	// pipeline, so a shorter result is by construction a cut.
	return o.emit(argv, raw.buf.Bytes(), candidate, true, s)
}

// Scan only after finding a substantial win. A credential-shaped row
// would change on recall, so keep the ordinary rendering in that case.
func (o Options) packedConsole(raw, normal []byte, kind string) ([]byte, bool) {
	var view string
	var ok bool
	if o.Templates {
		view, ok = analyze.ConsoleReport(raw, normal, kind)
	} else {
		view, ok = analyze.ConsoleSeries(raw, normal)
	}
	if !ok {
		return nil, false
	}
	var scanner recall.Scanner
	_, _ = scanner.Write(raw)
	if scanner.Found() {
		return nil, false
	}
	return []byte(view), true
}

// emit writes one reduced view. raw is the complete output the reader could
// have seen; text is the reduction. cut reports that the reducer dropped
// content present in raw, so a way back to the full output must be disclosed.
//
// The disclosure is offered when the reduction made a cut (cut is true) or the
// bytes shrank, whichever comes first: a reducer that slices a byte out of a
// line without losing a line still owes the reader a way back, and the byte
// comparison alone would miss it. The guard is therefore a superset of the old
// behaviour and can only ever disclose more, never less. This is the single
// place the never-worse guard lives.
func (o Options) emit(argv []string, raw, text []byte, cut bool, s Summary) Summary {
	if len(bytes.TrimSpace(text)) == 0 {
		// An empty reduction is not a reduction: print the raw bytes so the
		// reader is never handed an empty result.
		return o.passthrough(raw, s)
	}
	result := terminate(text)
	if guard.Hides(raw, result) {
		// The command failed, its output names an error, and the reduction
		// kept none of it. Whatever the reducer understood, the reader would
		// see a failure that looks clean, so the raw output goes through.
		s.Guarded = true
		return o.passthrough(raw, s)
	}
	if cut || len(raw) > len(result) {
		// Check space for the fixed-width recall ID before writing a record.
		note := recall.CutNote(raw, result)
		var exit string
		if s.Exit != 0 {
			exit = exitLine(s.Exit)
		}
		if len(result)+len(note)+recall.IDLength+1+len(exit) >= len(raw) {
			return o.passthrough(raw, s)
		}
		id := o.store(argv, raw, s.Exit)
		if id == "" {
			// The reduction dropped content and the recall store could not
			// keep it. Printing the cut view would hide it permanently, so
			// the raw output goes through instead.
			return o.passthrough(raw, s)
		}
		result = append(result, note+id+"\n"+exit...)
		s.Stored, s.ID = true, id
	}
	if len(result) >= len(raw) {
		// The hint must never make the output longer than the original.
		return o.passthrough(raw, s)
	}
	o.Stdout.Write(result)
	s.Returned = int64(len(result))
	return s
}

// emitMachine prints the view of a machine document that an injected flag
// produced. The document itself never reaches stdout, so every fallback that
// would print the raw bytes prints the reducer's text instead, and the recall
// hint appears only when the entry was stored and the hint fits.
func (o Options) emitMachine(argv []string, raw []byte, name string, res analyze.Result, s Summary) Summary {
	result := terminate([]byte(analyze.MachineView(name, res, raw, false)))
	var exit string
	if s.Exit != 0 {
		exit = exitLine(s.Exit)
	}
	var hint, id string
	if res.Cut || len(raw) > len(result) {
		if id = o.store(argv, raw, s.Exit); id != "" {
			hint = recall.CutNote(raw, result) + id + "\n"
		}
	}
	if hint != "" && len(result)+len(hint)+len(exit) < len(raw) {
		result = append(result, hint...)
		s.Stored, s.ID = true, id
	} else {
		result = terminate([]byte(analyze.MachineView(name, res, raw, true)))
	}
	result = append(result, exit...)
	o.Stdout.Write(result)
	s.Returned = int64(len(result))
	return s
}

// emitReport prints the view of a report file. The console output is not the
// original here, so the never-worse comparison is against report and console
// together, and it is never printed in place of the summary.
func (o Options) emitReport(argv []string, report, console []byte, res analyze.Result, s Summary) Summary {
	full := []byte(analyze.ReportSource(report, console))
	result := terminate([]byte(analyze.ReportSummary(res, console)))
	var exit string
	if s.Exit != 0 {
		exit = exitLine(s.Exit)
	}
	var hint, id string
	if !guard.Hides(console, result) {
		if id = o.store(argv, full, s.Exit); id != "" {
			hint = recall.CutNote(full, result) + id + "\n"
		}
	} else {
		s.Guarded = true
	}
	if hint != "" && len(result)+len(hint)+len(exit) < len(full) {
		result = append(append(result, hint...), exit...)
		s.Stored, s.ID = true, id
	} else {
		result = terminate([]byte(analyze.ReportView(res, string(console), "\n"+exit, s.Exit)))
	}
	o.Stdout.Write(result)
	s.Returned = int64(len(result))
	return s
}

// failed prints data followed by the exit status, for output that alone would
// not show that the command failed.
func (o Options) failed(data []byte, s Summary) Summary {
	result := append(append([]byte(nil), terminate(data)...), exitLine(s.Exit)...)
	o.Stdout.Write(result)
	s.Returned = int64(len(result))
	return s
}

func exitLine(code int) string { return fmt.Sprintf("tokensaver: exit %d\n", code) }

// passthrough prints the raw bytes unchanged and records the measurement.
func (o Options) passthrough(data []byte, s Summary) Summary {
	o.Stdout.Write(data)
	s.Returned = int64(len(data))
	return s
}

// terminate ensures a single trailing newline without otherwise altering the
// bytes, so a lossless view stays byte-exact.
func terminate(b []byte) []byte {
	if bytes.HasSuffix(b, []byte("\n")) {
		return b
	}
	return append(append([]byte(nil), b...), '\n')
}

func filterName(d filters.Decision) string {
	if d.Filter != nil {
		return d.Filter.Name
	}
	return "generic"
}

// effective skips leading assignments and wrappers such as env for the
// decision only; the child always runs exactly the argv it was given.
func effective(argv []string) []string {
	words, _ := filters.Effective(argv)
	return words
}

func (o Options) condense(d filters.Decision, raw []byte, exit int) ([]byte, bool) {
	if d.Filter != nil {
		out, ok := apply(d.Filter, string(raw), exit)
		return []byte(out), ok
	}
	// The generic writer returns the original bytes unless stripping is
	// explicit. Reuse the capture as a read-only candidate for packing or
	// passthrough, preserving the writer's ceiling in either mode.
	if len(raw) > condense.LosslessCeiling {
		return nil, false
	}
	if !o.Limits.Strip {
		return raw, true
	}
	w := condense.Alloc("", o.limits())
	if _, err := w.Write(raw); err != nil {
		return nil, false
	}
	if w.Overflowed() {
		return nil, false
	}
	return []byte(w.Finish()), true
}

// apply runs one filter. A panic or an error means unusable output, never a
// lost command.
func apply(e *filters.Entry, raw string, exit int) (out string, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = "", false
		}
	}()
	out, err := applyEntry(e, raw, exit)
	return out, err == nil
}

func (o Options) limits() condense.Limits {
	l := o.Limits
	if l.Chars <= 0 {
		l.Chars = 8000
	}
	if l.Lines <= 0 {
		l.Lines = 200
	}
	if n, ok := envInt("TOKENSAVER_MAX_CHARS"); ok && n >= 1 && n <= 262144 {
		l.Chars = n
	}
	if n, ok := envInt("TOKENSAVER_MAX_LINES"); ok && n >= 1 && n <= 10000 {
		l.Lines = n
	}
	return l
}

func envInt(name string) (int, bool) {
	v := os.Getenv(name)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (o Options) store(argv []string, raw []byte, exit int) string {
	wd, err := os.Getwd()
	if err != nil {
		wd = ""
	}
	id, err := o.Store.Save(recall.Entry{Command: argv, Dir: wd, Exit: exit}, raw)
	if err != nil {
		return ""
	}
	return id
}

func (o Options) report(s Summary) {
	if os.Getenv("TOKENSAVER_VERBOSE") != "1" {
		return
	}
	fmt.Fprintf(o.Stderr, "tool=run filter=%s original_bytes=%d returned_bytes=%d exit=%d error=%t\n",
		s.Filter, s.Original, s.Returned, s.Exit, s.Failed)
}

// isTerminal reports whether w looks like a human's screen. Any character
// device counts: a real terminal, but also sinks such as /dev/null, where
// passing through is right too, because nobody reads the output and
// condensing and storing it would be wasted work. Pipes, files and sockets
// condense normally.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
