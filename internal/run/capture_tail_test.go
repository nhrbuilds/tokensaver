//go:build unix

package run

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// A child that writes a burst and exits while tokensaver's own stdout is
// blocked must still have every byte delivered once the reader drains.
func TestCaptureDeliversTailUnderBlockedStdout(t *testing.T) {
	needShell(t)
	payload := strings.Repeat("tail-line\n", 20000) // 200 KB, past any pipe buffer
	o, _, _ := testOptions(t)
	o.Pass = true // passthrough writes as it reads, so a blocked stdout stalls the loop
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pw.Close()
		pr.Close()
	})
	o.Stdout = pw
	done := make(chan Summary, 1)
	go func() {
		s, err := Command(context.Background(), []string{shell, "-c", "yes tail-line | head -c 200000"}, o)
		if err != nil {
			t.Error(err)
		}
		done <- s
	}()
	// Nothing reads the pipe: tokensaver's write blocks while the child has
	// already exited. The capture loop must not discard the tail.
	time.Sleep(time.Second)
	var drained atomic.Int64
	allRead := make(chan struct{})
	go func() {
		io.CopyN(pwCounter{&drained}, pr, int64(len(payload)))
		close(allRead)
	}()
	var s Summary
	select {
	case s = <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("run did not finish after the reader drained")
	}
	pw.Close()
	<-allRead
	if drained.Load() != int64(len(payload)) {
		t.Fatalf("delivered %d of %d bytes; the tail was discarded", drained.Load(), len(payload))
	}
	if s.Returned != int64(len(payload)) {
		t.Fatalf("Returned = %d, want %d", s.Returned, len(payload))
	}
}

type pwCounter struct{ n *atomic.Int64 }

func (c pwCounter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return len(p), nil
}

// After the child is reaped, no escalation timer may kill its process group.
func TestKillTimerDisarmedWhenWaitReturns(t *testing.T) {
	needShell(t)
	var killed atomic.Int32
	old := killProcess
	killProcess = func(*exec.Cmd) { killed.Add(1) }
	t.Cleanup(func() { killProcess = old })
	o, _, _ := testOptions(t)
	o.Pass = true
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pw.Close()
		pr.Close()
	})
	o.Stdout = pw // blocked: the run cannot finish until we drain
	done := make(chan struct{})
	go func() {
		defer close(done)
		Command(context.Background(), []string{shell, "-c", "yes payload | head -c 200000; sleep 60"}, o)
	}()
	// Let the child write past the pipe buffer so the run blocks on stdout,
	// then forward a signal through the test process, which arms the timer.
	time.Sleep(500 * time.Millisecond)
	_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
	// The child dies from the forwarded signal and Wait reaps it. Five
	// seconds later the timer must not have fired.
	time.Sleep(6 * time.Second)
	go io.Copy(io.Discard, pr)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("run stuck after drain")
	}
	if killed.Load() != 0 {
		t.Fatalf("SIGKILL fired after the child was reaped")
	}
}
