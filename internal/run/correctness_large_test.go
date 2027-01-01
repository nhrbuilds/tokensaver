package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/guard"
	"tokensaver/internal/proc"
	"tokensaver/internal/recall"
)

// A multi-megabyte output below the capture limit passes through the runner
// unchanged in bounded time.
func TestCorrectnessLargeOutputThroughRunner(t *testing.T) {
	var b bytes.Buffer
	for i := 0; b.Len() < 2<<20; i++ {
		fmt.Fprintf(&b, "line-%06d payload\n", i)
	}
	data := b.Bytes()
	o, out, _ := testOptions(t)
	start := time.Now()
	s, err := o.Replay([]string{"ls"}, data, 0)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second*time.Duration(raceFactor) {
		t.Fatalf("2 MiB replay took %v", elapsed)
	}
	if !bytes.Equal(out.Bytes(), data) {
		t.Fatalf("large output changed: got %d want %d", out.Len(), len(data))
	}
	if s.Original != int64(len(data)) || s.Returned != int64(len(data)) || s.Stored || s.Evidence.Truncated {
		t.Fatalf("summary %+v", s)
	}
}

// Over the capture limit the sink streams the whole raw output and keeps no
// buffer; it never prints a middle-cut view.
func TestCorrectnessCaptureSinkOverLimitStreamsRaw(t *testing.T) {
	var streamed bytes.Buffer
	sink := &captureSink{stdout: &streamed}
	const chunk = 64 << 10
	written := 0
	for i := 0; written <= recall.MaxBytes+chunk; i++ {
		p := bytes.Repeat([]byte{byte(i)}, chunk)
		n, err := sink.Write(p)
		if err != nil || n != len(p) {
			t.Fatalf("write %d: %d, %v", i, n, err)
		}
		written += len(p)
		if sink.out.buf.Len() > recall.MaxBytes {
			t.Fatalf("capture buffer grew past the limit: %d", sink.out.buf.Len())
		}
	}
	if !sink.overflow {
		t.Fatal("expected the capture sink to overflow")
	}
	if sink.out.total != int64(written) {
		t.Fatalf("total %d, want %d", sink.out.total, written)
	}
	if streamed.Len() != written {
		t.Fatalf("streamed %d bytes, want %d", streamed.Len(), written)
	}
	if sink.out.buf.Len() != 0 {
		t.Fatalf("buffer retained %d bytes after overflow", sink.out.buf.Len())
	}
	if bytes.Contains(streamed.Bytes(), []byte("omitted")) {
		t.Fatal("raw stream carries an omission marker")
	}
	got := streamed.Bytes()
	last := byte(written/chunk - 1)
	if got[0] != 0 || got[chunk] != 1 || got[written-chunk] != last {
		t.Fatalf("start, middle or end bytes changed while streaming")
	}
}

// A real command past the capture limit also streams raw, with the summary
// reporting every byte and no storage.
func TestCorrectnessCommandOverCaptureLimitStreamsRaw(t *testing.T) {
	needShell(t)
	const size = recall.MaxBytes + 1
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{shell, "-c", fmt.Sprintf("yes line | head -c %d", size)}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.Len() != size {
		t.Fatalf("streamed %d bytes, want %d", out.Len(), size)
	}
	if s.Original != size || s.Returned != size || s.Stored || s.ID != "" {
		t.Fatalf("summary %+v", s)
	}
	if s.Exit != 0 || s.Failed || s.Evidence.Truncated {
		t.Fatalf("over-limit summary %+v", s)
	}
	got := out.Bytes()
	if !bytes.Equal(got[:5], []byte("line\n")) {
		t.Fatalf("start of stream changed: %q", got[:5])
	}
	if got[len(got)-1] != "line\n"[(size-1)%5] {
		t.Fatalf("end of stream changed")
	}
}

// A packed view is reversible: the existing expand path reconstructs the raw
// rows and the view also offers the recall entry as a way back.
func TestCorrectnessPackViewExpandsBack(t *testing.T) {
	var src strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&src, "building module=%03d step=%d complete\n", i, 2*i)
		if i == 50 {
			src.WriteString("warning: 50 slow build\n")
		}
	}
	raw := src.String()
	o, out, _ := testOptions(t)
	o.Pack = true
	s, err := o.Replay([]string{"external-build"}, []byte(raw), 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "pack" || !s.Stored {
		t.Fatalf("expected a packed view with a way back: %+v", s)
	}
	body := out.String()
	view, rest, ok := strings.Cut(body, "… ")
	if !ok || !strings.Contains(rest, "tokensaver recall "+s.ID) {
		t.Fatalf("packed view has no recall hint: %q", body)
	}
	if !guard.ExactSeries(raw, view) {
		t.Fatal("packed view does not match the raw series")
	}
	expanded, ok := guard.ExpandSeries(view, len(raw))
	if !ok || expanded != raw {
		t.Fatalf("packed view did not expand back to raw: ok=%t got %d bytes want %d", ok, len(expanded), len(raw))
	}
}

// When a background process keeps the output pipe open, the result says later
// output was not captured and the summary counts the notice.
func TestCorrectnessBackgroundProcessCutNotice(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	pidfile := filepath.Join(t.TempDir(), "bg.pid")
	s, err := Command(context.Background(), []string{shell, "-c", `echo before; sleep 60 & echo $! > "$1"`, "sh", pidfile}, o)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(pidfile); err == nil {
		if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && pid > 0 {
			if p, err := os.FindProcess(pid); err == nil {
				t.Cleanup(func() { _ = p.Kill() })
			}
		}
	}
	want := "before\n" + proc.CutNotice
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if s.Exit != 0 || s.Failed {
		t.Fatalf("summary %+v", s)
	}
	if s.Returned != int64(len(want)) {
		t.Fatalf("Returned = %d, want %d", s.Returned, len(want))
	}
	if !strings.Contains(proc.CutNotice, "background process") {
		t.Fatalf("cut notice contract changed: %q", proc.CutNotice)
	}
}
