package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"tokensaver/internal/analyze"
	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
)

// A read-only or failing recall directory makes the runner print the raw
// output: a cut view with no way back must never be printed.
func TestCorrectnessRecallFailurePrintsRaw(t *testing.T) {
	needShell(t)
	raw := "keep1\n" + strings.Repeat("noise padding line here\n", 300) + "keep2\n"
	script := "printf %s '" + raw + "'"
	check := func(t *testing.T, o Options, out *bytes.Buffer) {
		t.Helper()
		s, err := Command(context.Background(), []string{shell, "-c", script}, o)
		if err != nil {
			t.Fatal(err)
		}
		if got := out.String(); got != raw {
			t.Fatalf("cut view printed with no way back: got %d bytes want raw %d bytes", len(got), len(raw))
		}
		if strings.Contains(out.String(), "tokensaver recall ") {
			t.Fatalf("failed store still printed a recall hint")
		}
		if s.Stored || s.ID != "" {
			t.Fatalf("failed store reported stored: %+v", s)
		}
		if s.Evidence.Truncated || s.Evidence.Recoverable || !s.Evidence.Complete {
			t.Fatalf("failed store evidence %+v", s.Evidence)
		}
		if s.Returned != s.Original || s.Exit != 0 {
			t.Fatalf("raw fallback summary %+v", s)
		}
	}
	t.Run("store path is a regular file", func(t *testing.T) {
		o, out, _ := testOptions(t)
		blocked := filepath.Join(t.TempDir(), "recall-not-a-dir")
		if err := os.WriteFile(blocked, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		o.Store = recall.Store{Dir: blocked}
		check(t, o, out)
	})
	t.Run("store directory is read-only", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("permission bits do not stop writes on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		o, out, _ := testOptions(t)
		dir := filepath.Join(t.TempDir(), "recall")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0700) })
		o.Store = recall.Store{Dir: dir}
		check(t, o, out)
	})
	t.Run("store parent cannot be written", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("permission bits do not stop writes on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		o, out, _ := testOptions(t)
		parent := filepath.Join(t.TempDir(), "ro")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(parent, 0500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(parent, 0700) })
		o.Store = recall.Store{Dir: filepath.Join(parent, "recall")}
		check(t, o, out)
	})
}

// A filter that expands, or whose result is equal in length to the raw bytes,
// loses against the raw output.
func TestCorrectnessNeverWorseExpandingFilter(t *testing.T) {
	needShell(t)
	restore := applyEntry
	defer func() { applyEntry = restore }()
	raw := strings.Repeat("out line\n", 100) // 900 bytes
	cases := []struct {
		name string
		fn   func(*filters.Entry, string, int) (string, error)
	}{
		{"expands", func(_ *filters.Entry, r string, _ int) (string, error) { return r + strings.Repeat("x", 100), nil }},
		{"equal-but-different", func(_ *filters.Entry, r string, _ int) (string, error) { return strings.Repeat("z", len(r)), nil }},
		{"identical", func(_ *filters.Entry, r string, _ int) (string, error) { return r, nil }},
		{"multibyte-expands-bytes", func(_ *filters.Entry, r string, _ int) (string, error) {
			return strings.Repeat("\u20ac", len(r)/3+10), nil
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, out, _ := testOptions(t)
			applyEntry = c.fn
			s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
			if err != nil {
				t.Fatal(err)
			}
			if out.String() != raw {
				t.Fatalf("filter output replaced raw: %d bytes", out.Len())
			}
			if s.Returned != s.Original || s.Stored || s.ID != "" || s.Evidence.Truncated {
				t.Fatalf("summary after fallback: %+v", s)
			}
		})
	}
}

// An analyzer that expands output or returns an equal-length replacement
// loses against the raw bytes through the plan seam.
func TestCorrectnessNeverWorseExpandingAnalyzer(t *testing.T) {
	raw := strings.Repeat("ordinary output line\n", 60)
	cases := []struct {
		name string
		res  analyze.Result
	}{
		{"expands", analyze.Result{Text: raw + strings.Repeat("x", 50)}},
		{"expands-with-cut", analyze.Result{Text: raw + strings.Repeat("x", 50), Cut: true}},
		{"equal-but-different", analyze.Result{Text: strings.Repeat("z", len(raw))}},
		{"identical", analyze.Result{Text: raw}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, out, _ := testOptions(t)
			plan := analyze.Plan{Name: "expander", Reduce: func([]byte) analyze.Result { return c.res }}
			capture := rawOutput{buf: *bytes.NewBufferString(raw), total: int64(len(raw))}
			s := o.finish([]string{"ls"}, plan, capture, "", false, Summary{Original: int64(len(raw)), Comparable: true})
			if out.String() != raw {
				t.Fatalf("expanding analyzer replaced raw: %d bytes", out.Len())
			}
			if s.Returned != s.Original || s.Stored || s.ID != "" || s.Evidence.Truncated {
				t.Fatalf("summary after analyzer fallback: %+v", s)
			}
		})
	}
}

// A reduction equal to or longer than raw falls back to raw, and the recall
// hint is never added when it would make the output longer than raw.
func TestCorrectnessHintNeverLongerThanRaw(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_RUN", "")
	store := recall.Store{Dir: filepath.Join(home, "recall")}
	var out bytes.Buffer
	o := Options{Stdout: &out, Stderr: new(bytes.Buffer), Store: store}
	raw := []byte(strings.Repeat("a", 160))
	for _, exit := range []int{0, 7} {
		for k := 1; k <= len(raw); k++ {
			text := raw[:len(raw)-k]
			out.Reset()
			s := o.emit([]string{"probe"}, raw, text, true, Summary{Exit: exit})
			got := out.String()
			if len(got) > len(raw) {
				t.Fatalf("exit %d cut %d: output %d bytes is longer than raw %d", exit, k, len(got), len(raw))
			}
			if s.Stored {
				if int64(len(got)) != s.Returned || len(got) >= len(raw) {
					t.Fatalf("exit %d cut %d: stored output size %d summary %+v", exit, k, len(got), s)
				}
				if !strings.Contains(got, "tokensaver recall "+s.ID) {
					t.Fatalf("exit %d cut %d: stored output has no hint: %q", exit, k, got)
				}
			} else {
				if got != string(raw) {
					t.Fatalf("exit %d cut %d: un-stored fallback is not raw: %q", exit, k, got)
				}
				if s.Returned != int64(len(raw)) {
					t.Fatalf("exit %d cut %d: summary %+v", exit, k, s)
				}
			}
		}
	}
	for _, tc := range []struct {
		name string
		raw  string
		text string
		cut  bool
	}{
		{"equal", "same bytes\n", "same bytes\n", false},
		{"longer", "same bytes\n", "same bytes plus extra\n", false},
		{"equal-with-cut", "same bytes\n", "same bytes\n", true},
	} {
		out.Reset()
		s := o.emit([]string{"probe"}, []byte(tc.raw), []byte(tc.text), tc.cut, Summary{})
		if out.String() != tc.raw || s.Stored || s.Returned != int64(len(tc.raw)) {
			t.Fatalf("%s: output=%q summary=%+v", tc.name, out.String(), s)
		}
	}
}
