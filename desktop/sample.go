package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tokensaver/desktop/companion"
	"tokensaver/internal/cli"
	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

const (
	samplePrefix   = "tokensaver-sample-"
	checkTimeout   = 45 * time.Second
	directTimeout  = 15 * time.Second
	checkBusyError = "another check is already running. Wait for it to finish"
)

// Replaced in tests.
var sharedTimeout = 10 * time.Second

// Replaced in tests.
var (
	sampleDoctor = func(ctx context.Context, root string) (string, error) {
		return companion.DoctorContext(ctx, root, false)
	}
	sampleRegistry = func() (registry.Registry, error) { return registry.ProjectRegistry(registry.DefaultPort) }
	sharedProbe    = cli.ProbeEndpoint
	directProbe    = func(ctx context.Context, root string) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		var stderr bytes.Buffer
		err = cli.ProbeStdio(ctx, exe, []string{"--root", root, "--inspect", "--no-cache"}, &limitedBuffer{buf: &stderr, limit: 4096})
		if err != nil && ctx.Err() == nil {
			if last := lastLine(stderr.String()); last != "" {
				err = fmt.Errorf("%w (%s)", err, last)
			}
		}
		return err
	}
)

// Only one diagnostic run at a time. A second request fails fast.
var checkMu sync.Mutex

type limitedBuffer struct {
	buf   *bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// withSample runs fn against a private throwaway project so checks never need
// the user's folder. fn must honor ctx. The folder is removed only after fn
// has returned, so a timeout can never delete files still in use.
func withSample(ctx context.Context, fn func(ctx context.Context, root string) error) error {
	dir, err := os.MkdirTemp("", samplePrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module sample\n\ngo 1.22\n"), 0o600); err != nil {
		return err
	}
	return fn(ctx, root)
}

// The sample is never registered for Diagnostics, so doctor always warns
// that the shared server has no registration for it. Replace that line with
// an accurate note instead of hiding that the check did not run.
func sampleReport(text string, supportsTray bool) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !strings.HasPrefix(line, "warn optional tray MCP") {
			kept = append(kept, line)
			continue
		}
		if supportsTray {
			kept = append(kept, "skip shared server file access (run Test connection on the Shared server page)")
		} else {
			kept = append(kept, "skip shared server (not used on this platform)")
		}
	}
	return strings.Join(kept, "\n")
}

// DiagnosticsReport is the doctor output. Passed is false when a required
// check failed. Problem then names the failure shown after the output.
type DiagnosticsReport struct {
	Passed  bool   `json:"passed"`
	Text    string `json:"text"`
	Problem string `json:"problem,omitempty"`
}

// Diagnostics checks the CLI, local storage, agent settings and a real MCP
// read on a sample project.
func (a *App) Diagnostics() (DiagnosticsReport, error) {
	if !checkMu.TryLock() {
		return DiagnosticsReport{}, errors.New(checkBusyError)
	}
	defer checkMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	var text string
	var failure error
	err := withSample(ctx, func(ctx context.Context, root string) error {
		text, failure = sampleDoctor(ctx, root)
		return nil
	})
	if err != nil {
		return DiagnosticsReport{}, err
	}
	report := DiagnosticsReport{Passed: failure == nil, Text: sampleReport(text, a.SupportsTray())}
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		report.Passed = false
		report.Problem = "The checks timed out and were stopped. Try again, or run tokensaver doctor in a terminal."
	case failure != nil:
		report.Problem = strings.TrimPrefix(failure.Error(), "tokensaver command failed: ")
	}
	return report, nil
}

// Check states shown by Desktop. Unavailable means a prerequisite is
// missing, skipped means the check did not run.
const (
	checkPassed      = "passed"
	checkFailed      = "failed"
	checkSkipped     = "skipped"
	checkUnavailable = "unavailable"
)

// Check is one line of a connection test.
type Check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// ConnectionReport lists each check with its own result. State is passed
// only when every check passed.
type ConnectionReport struct {
	State  string  `json:"state"`
	Checks []Check `json:"checks"`
}

func timedOut(ctx context.Context, err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || (errors.As(err, &netErr) && netErr.Timeout())
}

// refused reports a dial failure other than a timeout: nothing is listening.
func refused(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial" && !op.Timeout()
}

// serverCheck classifies the authenticated status request.
func serverCheck(address string, err error) Check {
	c := Check{ID: "server", Label: "Shared server reachable", State: checkPassed,
		Detail: "The server on " + address + " proved it belongs to this computer’s TokenSaver."}
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist) || refused(err):
		c.State, c.Label = checkUnavailable, "Shared server is not running"
		c.Detail = "All workspaces setup needs the shared server. One project setup does not."
		c.Fix = "Choose Start shared server, then test again."
	case errors.Is(err, tray.ErrUnverified):
		c.State, c.Label = checkFailed, "Shared server could not be verified"
		c.Detail = "Another program, or TokenSaver for a different user, answered on " + address + "."
		c.Fix = "Quit other TokenSaver copies or the program using this port, then start the shared server again."
	case timedOut(context.Background(), err):
		c.State, c.Label = checkFailed, "Shared server did not respond"
		c.Detail = "No answer from " + address + " in time."
		c.Fix = "Quit TokenSaver from the tray icon, reopen it, then test again."
	default:
		c.State, c.Label = checkFailed, "Shared server check failed"
		c.Detail = err.Error()
		c.Fix = "Quit TokenSaver from the tray icon, reopen it, then test again."
	}
	return c
}

// removeStaleSamples discards registrations left by an interrupted test.
// Only roots created by withSample in the temporary folder that no longer
// exist qualify, so a user's folder can never match.
func removeStaleSamples(r registry.Registry) {
	grants, _, err := r.Grants()
	if err != nil {
		return
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return
	}
	for _, g := range grants {
		if g.Missing && filepath.Dir(g.Root) == tmp && strings.HasPrefix(filepath.Base(g.Root), samplePrefix) {
			_ = r.Discard(g.Root)
		}
	}
}

// sharedRead registers the throwaway sample only for the duration of one
// authenticated MCP read through the running server, then discards the
// registration without a revocation marker. No user folder is registered.
func sharedRead(ctx context.Context, r registry.Registry, root string) (c Check) {
	c = Check{ID: "shared", Label: "Shared server read a sample file", State: checkPassed,
		Detail: "An authenticated MCP read through the shared server succeeded on a temporary sample folder."}
	fail := func(err error) Check {
		c.State, c.Label = checkFailed, "Shared server file access failed"
		c.Detail = err.Error()
		c.Fix = "Quit TokenSaver from the tray icon, reopen it, then test again. If it still fails, use One project setup."
		if timedOut(ctx, err) {
			c.Detail = "The read did not finish in time and was stopped."
		}
		return c
	}
	e, err := r.Add(root)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := r.Discard(root); err != nil && c.State == checkPassed {
			c = fail(fmt.Errorf("the temporary sample access could not be removed: %w", err))
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, sharedTimeout)
	defer cancel()
	if err := sharedProbe(ctx, e); err != nil {
		return fail(err)
	}
	return c
}

func directRead(ctx context.Context, root string) Check {
	c := Check{ID: "direct", Label: "Direct MCP read passed", State: checkPassed,
		Detail: "TokenSaver started the way an agent starts it for One project and read a sample file."}
	ctx, cancel := context.WithTimeout(ctx, directTimeout)
	defer cancel()
	if err := directProbe(ctx, root); err != nil {
		c.State, c.Label = checkFailed, "Direct MCP read failed"
		c.Detail = err.Error()
		if timedOut(ctx, err) {
			c.Detail = "TokenSaver did not answer in time and was stopped."
		}
		c.Fix = "Run Diagnostics for details. Check that this copy of TokenSaver is still at the same location."
	}
	return c
}

// TestConnection checks the shared server and a direct connection
// separately. Each check reports only what it actually performed.
func (a *App) TestConnection() (ConnectionReport, error) {
	if !checkMu.TryLock() {
		return ConnectionReport{}, errors.New(checkBusyError)
	}
	defer checkMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	var checks []Check
	err := withSample(ctx, func(ctx context.Context, root string) error {
		r, err := sampleRegistry()
		if err != nil {
			checks = append(checks, Check{ID: "server", Label: "Shared server check failed", State: checkFailed,
				Detail: err.Error(), Fix: "Check the permissions of the .tokensaver folder in your home folder."})
		} else {
			_, statusErr := trayStatus(r)
			server := serverCheck(r.Address(), statusErr)
			checks = append(checks, server)
			if server.State == checkPassed {
				removeStaleSamples(r)
				checks = append(checks, sharedRead(ctx, r, root))
			}
		}
		if len(checks) < 2 {
			checks = append(checks, Check{ID: "shared", Label: "Shared server file access was not tested", State: checkSkipped,
				Detail: "The shared server must be reachable first."})
		}
		checks = append(checks, directRead(ctx, root))
		return nil
	})
	if err != nil {
		return ConnectionReport{}, err
	}
	report := ConnectionReport{State: checkPassed, Checks: checks}
	passed := 0
	for _, c := range checks {
		if c.State == checkPassed {
			passed++
		}
	}
	switch {
	case passed == 0:
		report.State = checkFailed
	case passed < len(checks):
		report.State = "partial"
	}
	return report, nil
}
