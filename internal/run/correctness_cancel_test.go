//go:build unix

package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Cancelling the context stops the child and its whole process group, and
// Command returns promptly with the signal exit status.
func TestCorrectnessCancelStopsProcessGroup(t *testing.T) {
	needShell(t)
	o, _, _ := testOptions(t)
	pidfile := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		s   Summary
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := Command(ctx, []string{shell, "-c", `sleep 30 & echo $! > "$1"; wait`, "sh", pidfile}, o)
		done <- result{s, err}
	}()
	var pid int
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(pidfile)
		if err == nil {
			if v, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && v > 0 {
				pid = v
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("child did not write its pid")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	start := time.Now()
	cancel()
	var got result
	select {
	case got = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Command did not return promptly after cancellation")
	}
	if got.err != nil {
		t.Fatalf("Command error: %v", got.err)
	}
	if !got.s.Failed || got.s.Exit != 128+int(syscall.SIGKILL) {
		t.Fatalf("cancelled child: exit=%d failed=%t, want %d", got.s.Exit, got.s.Failed, 128+int(syscall.SIGKILL))
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second*time.Duration(raceFactor) {
		t.Fatalf("cancellation took %v", elapsed)
	}
	gone := false
	for time.Now().Before(deadline.Add(2 * time.Second)) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			gone = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !gone {
		t.Fatalf("background process %d survived process-group cancellation", pid)
	}
}

// Cancellation is prompt even when the child trapped the polite signals.
func TestCorrectnessCancelPromptWithTrappedSignal(t *testing.T) {
	needShell(t)
	o, _, _ := testOptions(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	done := make(chan Summary, 1)
	go func() {
		s, _ := Command(ctx, []string{shell, "-c", `trap "" TERM INT; sleep 30`}, o)
		done <- s
	}()
	select {
	case s := <-done:
		if !s.Failed || s.Exit == 0 {
			t.Fatalf("cancelled child: %+v", s)
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second*time.Duration(raceFactor) {
			t.Fatalf("cancellation took %v", elapsed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Command hung after cancellation")
	}
}

// Repeated cancellations do not leave goroutines behind.
func TestCorrectnessCancelReleasesGoroutines(t *testing.T) {
	needShell(t)
	o, _, _ := testOptions(t)
	// Warm up once so package-level goroutines exist before the baseline.
	_, _ = Command(context.Background(), []string{shell, "-c", "true"}, o)
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	baseline := runtime.NumGoroutine()
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = Command(ctx, []string{shell, "-c", "sleep 30"}, o)
		}()
		time.Sleep(100 * time.Millisecond)
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d did not return after cancellation", i)
		}
	}
	settled := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline+4 {
			settled = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !settled {
		t.Fatalf("goroutines after cancellations: %d, baseline %d", runtime.NumGoroutine(), baseline)
	}
}
