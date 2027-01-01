package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

func TestSampleProjectIsRemoved(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var seen string
		err := withSample(context.Background(), func(_ context.Context, root string) error {
			seen = root
			info, err := os.Stat(root)
			if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
				t.Errorf("sample dir: %v %v", info, err)
			}
			if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
				t.Error(err)
			}
			if fail {
				return errors.New("boom")
			}
			return nil
		})
		if (err != nil) != fail {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(seen); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("sample left behind: %v", err)
		}
	}
}

// The sample must stay in place while a cancelled operation is still
// shutting down, and disappear once it has returned.
func TestSampleOutlivesCancelledWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var root string
	err := withSample(ctx, func(ctx context.Context, r string) error {
		root = r
		cancel()
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond)
		if _, err := os.Stat(filepath.Join(r, "go.mod")); err != nil {
			t.Error("sample removed while work was running")
		}
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("sample left behind after cancel")
	}
}

func TestSampleReportNotesSkippedSharedCheck(t *testing.T) {
	text := "ok a\nwarn optional tray MCP on port 8765: no registration for this project and port\nwarn b\n"
	if got := sampleReport(text, true); got != "ok a\nskip shared server file access (run Test connection on the Shared server page)\nwarn b" {
		t.Fatalf("%q", got)
	}
	if got := sampleReport(text, false); !strings.Contains(got, "skip shared server (not used on this platform)") {
		t.Fatalf("%q", got)
	}
}

type connectionFixture struct {
	r        registry.Registry
	mu       sync.Mutex
	probed   []string
	direct   int
	sampleOK bool
}

// connectionTest isolates HOME and replaces the network-facing probes.
func connectionTest(t *testing.T, status func() (int, error), shared func(context.Context, registry.Endpoint) error, direct func(context.Context, string) error) *connectionFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	f := &connectionFixture{r: r}
	oldStatus, oldShared, oldDirect, oldRegistry := trayStatus, sharedProbe, directProbe, sampleRegistry
	t.Cleanup(func() {
		trayStatus, sharedProbe, directProbe, sampleRegistry = oldStatus, oldShared, oldDirect, oldRegistry
	})
	sampleRegistry = func() (registry.Registry, error) { return r, nil }
	trayStatus = func(registry.Registry) (int, error) { return status() }
	sharedProbe = func(ctx context.Context, e registry.Endpoint) error {
		f.mu.Lock()
		f.probed = append(f.probed, e.Root)
		f.mu.Unlock()
		// The temporary registration must exist during the read.
		if got, err := r.Read(strings.SplitN(e.Token, ".", 2)[0]); err != nil || got.Root != e.Root {
			t.Errorf("sample not registered during read: %v", err)
		}
		return shared(ctx, e)
	}
	directProbe = func(ctx context.Context, root string) error {
		f.mu.Lock()
		f.direct++
		f.mu.Unlock()
		return direct(ctx, root)
	}
	return f
}

// assertClean checks that no sample, registration or revocation remains.
func (f *connectionFixture) assertClean(t *testing.T) {
	t.Helper()
	grants, invalid, err := f.r.Grants()
	if err != nil || invalid != 0 || len(grants) != 0 {
		t.Fatalf("registrations left: %v %d %v", grants, invalid, err)
	}
	home, _ := os.UserHomeDir()
	files, _ := os.ReadDir(filepath.Join(home, ".tokensaver", "projects", fmt.Sprint(registry.DefaultPort)))
	for _, file := range files {
		t.Errorf("registry file left behind: %s", file.Name())
	}
	for _, root := range f.probed {
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("sample left behind: %s", root)
		}
	}
}

func states(r ConnectionReport) string {
	var out []string
	for _, c := range r.Checks {
		out = append(out, c.ID+"="+c.State)
	}
	return r.State + ":" + strings.Join(out, ",")
}

func ok() (int, error) { return 1, nil }

func TestConnectionAllPassed(t *testing.T) {
	f := connectionTest(t, ok,
		func(context.Context, registry.Endpoint) error { return nil },
		func(context.Context, string) error { return nil })
	report, err := (&App{}).TestConnection()
	if err != nil {
		t.Fatal(err)
	}
	if got := states(report); got != "passed:server=passed,shared=passed,direct=passed" {
		t.Fatal(got)
	}
	if len(f.probed) != 1 || f.direct != 1 {
		t.Fatalf("probes: %v %d", f.probed, f.direct)
	}
	f.assertClean(t)
}

// A healthy status endpoint must not be reported as working file access.
func TestConnectionStatusOKButReadFails(t *testing.T) {
	f := connectionTest(t, ok,
		func(context.Context, registry.Endpoint) error { return errors.New("condense read failed") },
		func(context.Context, string) error { return nil })
	report, _ := (&App{}).TestConnection()
	if got := states(report); got != "partial:server=passed,shared=failed,direct=passed" {
		t.Fatal(got)
	}
	shared := report.Checks[1]
	if !strings.Contains(shared.Detail, "condense read failed") || shared.Fix == "" || strings.Contains(shared.Label, "passed") {
		t.Fatalf("%+v", shared)
	}
	f.assertClean(t)
}

func TestConnectionTrayUnavailable(t *testing.T) {
	refusedErr := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	for name, err := range map[string]error{"no identity": os.ErrNotExist, "refused": refusedErr} {
		t.Run(name, func(t *testing.T) {
			f := connectionTest(t, func() (int, error) { return 0, err },
				func(context.Context, registry.Endpoint) error { t.Error("shared read without a server"); return nil },
				func(context.Context, string) error { return nil })
			report, _ := (&App{}).TestConnection()
			if got := states(report); got != "partial:server=unavailable,shared=skipped,direct=passed" {
				t.Fatal(got)
			}
			if report.Checks[1].Label != "Shared server file access was not tested" || report.Checks[0].Fix == "" {
				t.Fatalf("%+v", report.Checks)
			}
			f.assertClean(t)
		})
	}
}

func TestConnectionAuthenticationFailure(t *testing.T) {
	f := connectionTest(t, func() (int, error) { return 0, tray.ErrUnverified },
		func(context.Context, registry.Endpoint) error {
			t.Error("read sent to an unverified server")
			return nil
		},
		func(context.Context, string) error { return errors.New("exit status 1") })
	report, _ := (&App{}).TestConnection()
	if got := states(report); got != "failed:server=failed,shared=skipped,direct=failed" {
		t.Fatal(got)
	}
	if !strings.Contains(report.Checks[0].Label, "verified") || !strings.Contains(report.Checks[0].Detail, "127.0.0.1:") {
		t.Fatalf("%+v", report.Checks[0])
	}
	f.assertClean(t)
}

// A stuck read is stopped by its deadline and still cleaned up.
func TestConnectionTimeoutStopsWork(t *testing.T) {
	var stopped sync.WaitGroup
	stopped.Add(1)
	f := connectionTest(t, ok,
		func(ctx context.Context, _ registry.Endpoint) error {
			defer stopped.Done()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Minute):
				t.Error("deadline not applied")
				return nil
			}
		},
		func(context.Context, string) error { return nil })
	old := sharedTimeout
	sharedTimeout = 50 * time.Millisecond
	t.Cleanup(func() { sharedTimeout = old })
	start := time.Now()
	report, _ := (&App{}).TestConnection()
	stopped.Wait()
	if time.Since(start) > 5*time.Second {
		t.Fatal("timeout not enforced")
	}
	if got := states(report); got != "partial:server=passed,shared=failed,direct=passed" {
		t.Fatal(got)
	}
	if !strings.Contains(report.Checks[1].Detail, "stopped") {
		t.Fatalf("%+v", report.Checks[1])
	}
	f.assertClean(t)
}

func TestConnectionRejectsOverlap(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	connectionTest(t, ok,
		func(context.Context, registry.Endpoint) error { close(entered); <-release; return nil },
		func(context.Context, string) error { return nil })
	app := &App{}
	done := make(chan struct{})
	go func() { defer close(done); app.TestConnection() }()
	<-entered
	if _, err := app.TestConnection(); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("overlap allowed: %v", err)
	}
	if _, err := app.Diagnostics(); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("overlap allowed: %v", err)
	}
	close(release)
	<-done
}

// Registrations left by an interrupted earlier test are discarded, while a
// user's missing folder is never touched.
func TestConnectionRemovesOnlyStaleSamples(t *testing.T) {
	f := connectionTest(t, ok,
		func(context.Context, registry.Endpoint) error { return nil },
		func(context.Context, string) error { return nil })
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stale, err := os.MkdirTemp(tmp, samplePrefix)
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(home, "work", samplePrefix+"mine")
	if err := os.MkdirAll(user, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{stale, user} {
		if _, err := f.r.Add(dir); err != nil {
			t.Fatal(err)
		}
		os.RemoveAll(dir)
	}
	if _, err := (&App{}).TestConnection(); err != nil {
		t.Fatal(err)
	}
	grants, _, _ := f.r.Grants()
	if len(grants) != 1 || grants[0].Root != user {
		t.Fatalf("grants = %+v", grants)
	}
}

func TestDiagnosticsKeepsOutputOnFailure(t *testing.T) {
	old := sampleDoctor
	t.Cleanup(func() { sampleDoctor = old })
	sampleDoctor = func(ctx context.Context, root string) (string, error) {
		return "ok cache disabled\nwarn optional tray MCP on port 8765: no registration\n", errors.New("tokensaver command failed: MCP stdio: condense read failed")
	}
	report, err := (&App{}).Diagnostics()
	if err != nil || report.Passed || report.Problem != "MCP stdio: condense read failed" || !strings.HasPrefix(report.Text, "ok cache disabled\nskip") {
		t.Fatalf("%+v %v", report, err)
	}
	sampleDoctor = func(ctx context.Context, root string) (string, error) { return "ok all\n", nil }
	if report, _ := (&App{}).Diagnostics(); !report.Passed || report.Problem != "" {
		t.Fatalf("%+v", report)
	}
}
