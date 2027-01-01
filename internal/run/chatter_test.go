package run

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// slowWriter stalls on every write, like a consumer that drains slowly.
type slowWriter struct {
	buf   bytes.Buffer
	delay time.Duration
}

func (w *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(w.delay)
	return w.buf.Write(p)
}

// A grandchild that keeps writing after the command exited must not hold the
// run open, and every byte the command itself wrote is still delivered.
func TestRunBoundsChatteringGrandchild(t *testing.T) {
	needShell(t)
	cases := []struct {
		name, code string
		pass       bool
		delay      time.Duration
		payload    int // bytes of "x" the child itself writes
	}{
		{name: "slow chatter", code: "(i=0; while [ $i -lt 200 ]; do echo c; sleep 0.1; i=$((i+1)); done) &"},
		{name: "flood", code: "timeout 20 yes c &", pass: true},
		// Over 10 MiB with a consumer slower than the chatter interval.
		{name: "slow consumer", code: "(i=0; while [ $i -lt 200 ]; do echo c; sleep 0.1; i=$((i+1)); done) & head -c 11000000 /dev/zero | tr '\\0' x",
			pass: true, delay: 10 * time.Millisecond, payload: 11000000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o, _, _ := testOptions(t)
			w := &slowWriter{delay: tc.delay}
			o.Stdout, o.Pass = w, tc.pass
			done := make(chan struct{})
			go func() {
				defer close(done)
				if _, err := Command(context.Background(), []string{shell, "-c", tc.code}, o); err != nil {
					t.Error(err)
				}
			}()
			select {
			case <-done:
			case <-time.After(12 * time.Second):
				t.Fatal("run did not finish while a grandchild kept writing")
			}
			if got := bytes.Count(w.buf.Bytes(), []byte("x")); got != tc.payload {
				t.Fatalf("delivered %d of %d child bytes", got, tc.payload)
			}
		})
	}
}

// A background process that is still producing is read to its end, and reading
// that stops early is said.
func TestRunBackgroundOutput(t *testing.T) {
	needShell(t)
	const notice = "later output was not captured"
	for _, tc := range []struct {
		name, code, want string
		cut              bool
	}{
		{"working", "echo started; (for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do echo step; sleep 0.1; done; echo LATE-ERROR) &", "LATE-ERROR", false},
		{"silent", "printf started; sleep 3 &", "started", true},
		{"condensed", "yes filler | head -n 300; sleep 3 &", "filler", true},
		{"endless", "echo started; (i=0; while [ $i -lt 200 ]; do echo c; sleep 0.1; i=$((i+1)); done) &", "started", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, out, _ := testOptions(t)
			s, err := Command(context.Background(), []string{shell, "-c", tc.code}, o)
			if err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if s.Exit != 0 || !strings.Contains(got, tc.want) || strings.Contains(got, notice) != tc.cut {
				t.Fatalf("exit=%d: %q", s.Exit, got)
			}
			if tc.cut && !strings.Contains(got, "\ntokensaver: a background") {
				t.Fatalf("notice not on its own line: %q", got)
			}
			if s.Returned != int64(len(got)) {
				t.Fatalf("Returned = %d, want %d", s.Returned, len(got))
			}
		})
	}
}
