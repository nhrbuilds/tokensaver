package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Stress: hostile child output must never crash run, never lose bytes
// silently, and never produce more output than the raw stream.
func TestStressHostileOutput(t *testing.T) {
	needShell(t)
	cases := []struct {
		name string
		code string
	}{
		{"invalid utf8", "printf 'a\\377b\\376c\\n'"},
		{"nul bytes", "printf 'a\\0b\\0c\\n'"},
		{"ansi only", "printf '\\033[1m\\033[0m\\033[31mred\\033[0m\\n'"},
		{"huge single line", "head -c 4000000 /dev/zero | tr '\\0' x; echo"},
		{"empty output", "true"},
		{"only newlines", "yes | head -n 5000"},
		{"binary", "head -c 65536 /dev/urandom"},
		{"crlf", "printf 'a\\r\\nb\\r\\n'"},
		{"interleaved streams", "for i in 1 2 3 4 5; do echo out$i; echo err$i >&2; done"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o, out, _ := testOptions(t)
			s, err := Command(context.Background(), []string{shell, "-c", tc.code}, o)
			if err != nil {
				t.Fatal(err)
			}
			if s.Returned > s.Original {
				t.Fatalf("returned %d bytes for %d raw bytes", s.Returned, s.Original)
			}
			if out.Len() != int(s.Returned) {
				t.Fatalf("wrote %d bytes but summary says %d", out.Len(), s.Returned)
			}
			if s.Stored {
				// A stored entry must round trip byte for byte.
				_, raw, err := o.Store.Load(s.ID)
				if err != nil {
					t.Fatal(err)
				}
				if int64(len(raw)) != s.Original {
					t.Fatalf("recall holds %d bytes, original was %d", len(raw), s.Original)
				}
			}
		})
	}
}

func TestStressParallelRuns(t *testing.T) {
	needShell(t)
	// Environment and registry are process-wide: configure them once here,
	// then only swap the writers inside the goroutines.
	base, _, _ := testOptions(t)
	var wg sync.WaitGroup
	errs := make(chan string, 32)
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			var out, errBuf bytes.Buffer
			o := base
			o.Stdout, o.Stderr = &out, &errBuf
			s, err := Command(context.Background(), []string{shell, "-c", "seq 1 2000"}, o)
			if err != nil {
				errs <- err.Error()
				return
			}
			if s.Returned > s.Original || out.Len() != int(s.Returned) {
				errs <- "size mismatch"
			}
		})
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// A giant line that reaches the generic condenser (grep is a verbose
// family) must come back bounded, with the pattern's head preserved.
func TestStressCondensedGiantLine(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	dir := t.TempDir()
	giant := strings.Repeat("x", 2<<20)
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte("needle"+giant+"\nsmall\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	s, err := Command(context.Background(), []string{"grep", "needle", "big.txt"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 0 {
		t.Fatalf("exit %d", s.Exit)
	}
	if out.Len() > 4<<20 {
		t.Fatalf("returned %d bytes, condenser did not bound the line", out.Len())
	}
	if !strings.Contains(out.String(), "needle") {
		t.Fatal("lost the pattern")
	}
}

// Broken environment values must fall back to the defaults instead of
// disabling or exploding the condenser.
func TestStressBrokenEnvironmentLimits(t *testing.T) {
	needShell(t)
	for _, env := range [][2]string{
		{"TOKENSAVER_MAX_CHARS", "0"},
		{"TOKENSAVER_MAX_CHARS", "-5000"},
		{"TOKENSAVER_MAX_LINES", "0"},
		{"TOKENSAVER_MAX_LINES", "-2"},
	} {
		t.Run(env[0]+"="+env[1], func(t *testing.T) {
			t.Setenv(env[0], env[1])
			o, out, _ := testOptions(t)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(strings.Repeat("needle line\n", 400)), 0600); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			done := make(chan error, 1)
			go func() {
				_, err := Command(context.Background(), []string{"grep", "needle", "f.txt"}, o)
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("broken limit hung the command")
			}
			if out.Len() == 0 {
				t.Fatal("no output")
			}
		})
	}
}

// The child must receive the parent's stdin even when its output is
// condensed afterwards.
func TestStressStdinFlowsToChild(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := w.WriteString("piped-in\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	o.Stdin = r
	s, err := Command(context.Background(), []string{shell, "-c", "cat; echo done"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 0 {
		t.Fatalf("exit %d", s.Exit)
	}
	if got := out.String(); got != "piped-in\ndone\n" {
		t.Fatalf("child lost stdin: %q", got)
	}
}
