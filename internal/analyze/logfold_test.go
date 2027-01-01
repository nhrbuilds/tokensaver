package analyze

import (
	"fmt"
	"strings"
	"testing"
)

func padLog(prefix string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(prefix)
		b.WriteString(" info line ")
		b.WriteString(itoa(i))
		b.WriteString("\n")
	}
	return b.String()
}

// A Python traceback keeps its frames and the exception line.
func TestFoldLogKeepsPythonTraceback(t *testing.T) {
	log := padLog("app", 120) +
		"Traceback (most recent call last):\n" +
		"  File \"app.py\", line 10, in <module>\n" +
		"    run()\n" +
		"  File \"app.py\", line 6, in run\n" +
		"    boom()\n" +
		"ValueError: nope\n" +
		padLog("app", 30)
	out, _ := FoldLog(log)
	for _, want := range []string{
		`File "app.py", line 10`, `File "app.py", line 6`, "ValueError: nope",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("traceback frame lost %q:\n%s", want, out)
		}
	}
}

// A Go panic keeps the goroutine frames under the header.
func TestFoldLogKeepsGoPanicFrames(t *testing.T) {
	log := padLog("svc", 120) +
		"panic: runtime error: index out of range [3] with length 3\n" +
		"goroutine 1 [running]:\n" +
		"main.boom()\n" +
		"\t/app/main.go:12 +0x25\n" +
		"main.main()\n" +
		"\t/app/main.go:20 +0x40\n" +
		padLog("svc", 30)
	out, _ := FoldLog(log)
	for _, want := range []string{"panic: runtime error", "goroutine 1 [running]:", "main.boom()", "/app/main.go:12", "main.main()"} {
		if !strings.Contains(out, want) {
			t.Fatalf("panic frame lost %q:\n%s", want, out)
		}
	}
}

// npm's own error prefix survives a fold.
func TestFoldLogKeepsNpmErr(t *testing.T) {
	log := padLog("npm", 120) +
		"npm ERR! code ELIFECYCLE\n" +
		"npm ERR! errno 1\n" +
		"npm ERR! app@1.0.0 build: `tsc`\n" +
		padLog("npm", 30)
	out, _ := FoldLog(log)
	if !strings.Contains(out, "npm ERR! code ELIFECYCLE") {
		t.Fatalf("npm ERR! line lost:\n%s", out)
	}
}

// Java cause chains, chained Python tracebacks and Go goroutine dumps survive
// a fold whole.
func TestFoldLogKeepsChainedBlocks(t *testing.T) {
	for name, block := range map[string]string{
		"java": `Exception in thread "main" java.lang.RuntimeException: wrap
	at app.Main.run(Main.java:10)
Caused by: java.lang.Throwable: root
	at app.Db.open(Db.java:4)
	... 1 more`,
		"python": `Traceback (most recent call last):
  File "a.py", line 2, in load
KeyError: 'x'

During handling of the above exception, another exception occurred:

Traceback (most recent call last):
  File "a.py", line 4, in load
app.NotFound: x`,
		"go": `goroutine 1 [running]:
main.(*T).boom(0xc000, {0x1, 0x2})
	/app/main.go:12 +0x25
created by main.main in goroutine 1
	/app/main.go:20 +0x40

goroutine 18 [chan receive]:
main.worker(0x1)
	/app/w.go:7 +0x1`,
	} {
		out, _ := FoldLog(padLog("svc", 120) + block + "\n" + padLog("svc", 30))
		for _, want := range strings.Split(block, "\n") {
			if !strings.Contains(out, want) {
				t.Errorf("%s: dropped %q", name, want)
			}
		}
	}
}

// Kubernetes failure reasons survive a fold.
func TestFoldLogKeepsKubeReasons(t *testing.T) {
	log := padLog("kube", 120) +
		"Back-off restarting failed container: OOMKilled\n" +
		"State: Waiting  Reason: CrashLoopBackOff\n" +
		padLog("kube", 30)
	out, _ := FoldLog(log)
	for _, want := range []string{"OOMKilled", "CrashLoopBackOff"} {
		if !strings.Contains(out, want) {
			t.Fatalf("kube reason lost %q:\n%s", want, out)
		}
	}
}

// Requirement 2.9: a unique failure line survives even without an error word.
func TestFoldLogKeepsUniqueLineWithoutErrorWord(t *testing.T) {
	var lines []string
	for i := 0; i < 200; i++ {
		status := 200
		if i == 100 {
			status = 503
		}
		lines = append(lines, fmt.Sprintf("2026-01-01T10:%02d:%02dZ upstream returned status=%d for /pay in %dms request_id=r%d", i/60, i%60, status, 20+i%50, i))
	}
	out, cut := FoldLog(strings.Join(lines, "\n"))
	want := strings.Join([]string{
		lines[0], "  (×100 similar)", lines[100], lines[101], "  (×99 similar)",
	}, "\n")
	if !cut || out != want {
		t.Fatalf("cut=%v, got:\n%s\nwant:\n%s", cut, out, want)
	}
}

// Requirement 2.9: only timestamps, durations, IDs and counters are volatile.
func TestFoldLogMergesOnlyVolatileDifferences(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		merge bool
	}{
		{"2026-01-01T10:00:00.5+02:00 ready", "2026-01-02T11:30:09Z ready", true},
		{"2026/01/01 10:00:00 ready", "2026/01/02 11:00:00 ready", true},
		{`[02/Jan/2026:10:00:00 +0000] "GET /"`, `[03/Jan/2026:11:00:01 +0000] "GET /"`, true},
		{"done in 3ms", "done in 12ms", true},
		{"done duration_ms=12", "done duration_ms=41", true},
		{`{"latency":1.5,"ok":true}`, `{"latency":4,"ok":true}`, true},
		{"job 9f1c2e4a-1b2c-4d5e-8f90-aabbccddeeff done", "job 00000000-1b2c-4d5e-8f90-aabbccddee00 done", true},
		{"container 3fa9c1d07b2e stopped", "container 77b0aa19cc4d stopped", true},
		{"ok trace_id=abc123", "ok trace_id=zz9", true},
		{"retrying, attempt 1", "retrying, attempt 2", true},
		{"status=200", "status=503", false},
		{"GET /health 200", "GET /health 500", false},
		{"exit code 1", "exit code 137", false},
		{"listening on :8080", "listening on :8081", false},
		{"at main.go:12", "at main.go:13", false},
		{"level=info msg=x", "level=warn msg=x", false},
		{"GET /users/3fa9c1d07b2e", "GET /users/77b0aa19cc4d", false},
		{"GET /a?seq=1", "GET /a?seq=2", false},
		{"open /d/2026-01-01T10:00:00", "open /d/2026-01-02T10:00:00", false},
		{"cert expires 2026-01-01", "cert expires 2027-01-01", false},
		{"code 0x80070005", "code 0x80070057", false},
		{"cpu limit 100m", "cpu limit 200m", false},
		{"request id missing", "request id invalid", false},
		{"  step 3ms", "  step 4ms", false},
	} {
		in := strings.Repeat(c.a+"\n", 3) + strings.Repeat(c.b+"\n", 3)
		out, _ := FoldLog(in)
		if merged := !strings.Contains(out, c.b); merged != c.merge {
			t.Errorf("%q + %q: merged=%v want %v:\n%s", c.a, c.b, merged, c.merge, out)
		}
	}
}

// Requirement 2.9: repeats fold only when consecutive, so order is kept, and
// repeated stack frames stay in place.
func TestFoldLogKeepsOrderAndFrames(t *testing.T) {
	in := strings.Repeat("connect\ndisconnect\n", 5) + strings.TrimRight(strings.Repeat("main.rec()\n\t/app/x.go:5 +0x1\n", 5), "\n")
	if out, cut := FoldLog(in); cut || out != in {
		t.Fatalf("cut=%v:\n%s", cut, out)
	}
}
