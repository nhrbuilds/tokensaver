package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"tokensaver/internal/analyze"
	"tokensaver/internal/evidence"
	"tokensaver/internal/recall"
)

// Exit statuses pass through unchanged, including a killed process, and a
// failing command is always marked failed.
func TestCorrectnessExitStatusTable(t *testing.T) {
	needShell(t)
	for _, c := range []struct {
		name string
		argv []string
		want int
		skip bool
	}{
		{"zero", []string{shell, "-c", "exit 0"}, 0, false},
		{"one", []string{shell, "-c", "exit 1"}, 1, false},
		{"seven", []string{shell, "-c", "exit 7"}, 7, false},
		{"killed", []string{shell, "-c", "kill -KILL $$"}, 128 + int(syscall.SIGKILL), runtime.GOOS == "windows"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.skip {
				t.Skip("signal exit codes differ on this platform")
			}
			o, _, _ := testOptions(t)
			s, err := Command(context.Background(), c.argv, o)
			if err != nil {
				t.Fatal(err)
			}
			if s.Exit != c.want || s.Failed != (c.want != 0) {
				t.Fatalf("exit=%d failed=%t, want exit=%d failed=%t", s.Exit, s.Failed, c.want, c.want != 0)
			}
			if s.Evidence.Truncated || !s.Evidence.Complete {
				t.Fatalf("empty output status: %+v", s.Evidence)
			}
		})
	}
	if runtime.GOOS != "windows" {
		t.Run("not-executable", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tool")
			if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0644); err != nil {
				t.Fatal(err)
			}
			o, _, _ := testOptions(t)
			s, err := Command(context.Background(), []string{path}, o)
			if err != nil {
				t.Fatal(err)
			}
			if s.Exit != 126 || !s.Failed {
				t.Fatalf("exit %d failed %t, want 126/true", s.Exit, s.Failed)
			}
		})
	}
	t.Run("not-found", func(t *testing.T) {
		o, _, _ := testOptions(t)
		s, err := Command(context.Background(), []string{"tokensaver-no-such-command-correctness"}, o)
		if err != nil {
			t.Fatal(err)
		}
		if s.Exit != 127 || !s.Failed || s.Comparable {
			t.Fatalf("exit %d failed %t comparable %t", s.Exit, s.Failed, s.Comparable)
		}
	})
}

// A failing command with no output is still a failure; the summary carries the
// status even though there is no text to append it to.
func TestCorrectnessFailingEmptyOutputIsNotSuccess(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{shell, "-c", "exit 7"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 7 || !s.Failed {
		t.Fatalf("exit=%d failed=%t, want 7/true", s.Exit, s.Failed)
	}
	if out.Len() != 0 || s.Original != 0 || s.Returned != 0 || s.Stored || s.ID != "" {
		t.Fatalf("empty failing command: out=%q summary=%+v", out.String(), s)
	}
}

// A clean analyzer view of a failing command must not read as success: the
// exit status is either named in the view or the raw output is printed.
func TestCorrectnessFailingCommandWithCleanAnalyzerStillFails(t *testing.T) {
	t.Run("clean cut view keeps the exit line", func(t *testing.T) {
		o, out, _ := testOptions(t)
		raw := strings.Repeat("noise line without keywords\n", 40)
		plan := analyze.Plan{Name: "fake", Reduce: func([]byte) analyze.Result {
			return analyze.Result{Text: "all checks passed", Clean: true}
		}}
		capture := rawOutput{buf: *bytes.NewBufferString(raw), total: int64(len(raw))}
		s := o.finish([]string{"fake"}, plan, capture, "", false, Summary{Original: int64(len(raw)), Comparable: true, Exit: 7, Failed: true})
		if s.Exit != 7 || !s.Failed {
			t.Fatalf("summary %+v", s)
		}
		if !strings.Contains(out.String(), "tokensaver: exit 7\n") {
			t.Fatalf("exit line missing from reduced view: %q", out.String())
		}
		if !s.Stored || s.ID == "" {
			t.Fatalf("cut view did not store raw output: %+v", s)
		}
		_, stored, err := o.Store.Load(s.ID)
		if err != nil || string(stored) != raw {
			t.Fatalf("recall did not keep raw output: %v", err)
		}
	})
	t.Run("diagnostic guard prints raw", func(t *testing.T) {
		o, out, _ := testOptions(t)
		raw := "error: something broke\n" + strings.Repeat("padding line\n", 40)
		plan := analyze.Plan{Name: "fake", Reduce: func([]byte) analyze.Result {
			return analyze.Result{Text: "all checks passed", Clean: true}
		}}
		capture := rawOutput{buf: *bytes.NewBufferString(raw), total: int64(len(raw))}
		s := o.finish([]string{"fake"}, plan, capture, "", false, Summary{Original: int64(len(raw)), Comparable: true, Exit: 7, Failed: true})
		if s.Exit != 7 || !s.Failed {
			t.Fatalf("summary %+v", s)
		}
		if out.String() != raw {
			t.Fatalf("a clean reduction hid the failure; output = %q", out.String())
		}
		if s.Evidence.Truncated || s.Evidence.Recoverable {
			t.Fatalf("raw fallback evidence %+v", s.Evidence)
		}
	})
	t.Run("no findings on failure keeps raw and exit", func(t *testing.T) {
		o, out, _ := testOptions(t)
		raw := "error: boom\n" + strings.Repeat("padding line\n", 40)
		plan := analyze.Plan{Name: "fake", Reduce: func([]byte) analyze.Result {
			return analyze.Result{Text: "0 passed", NoFindings: true, Clean: true}
		}}
		capture := rawOutput{buf: *bytes.NewBufferString(raw), total: int64(len(raw))}
		s := o.finish([]string{"fake"}, plan, capture, "", false, Summary{Original: int64(len(raw)), Comparable: true, Exit: 2, Failed: true})
		if s.Exit != 2 || !s.Failed {
			t.Fatalf("summary %+v", s)
		}
		if got := out.String(); got != raw+"tokensaver: exit 2\n" {
			t.Fatalf("output = %q, want raw plus exit line", got)
		}
	})
	t.Run("injected machine view keeps the exit line", func(t *testing.T) {
		o, out, _ := testOptions(t)
		raw := "{\"numPassedTests\":1,\"numFailedTests\":0}\n" + strings.Repeat("noise line\n", 60)
		plan := analyze.Plan{Name: "fake", Reduce: func([]byte) analyze.Result {
			return analyze.Result{Text: "all checks passed", Clean: true}
		}}
		capture := rawOutput{buf: *bytes.NewBufferString(raw), total: int64(len(raw))}
		s := o.finish([]string{"fake", "-json"}, plan, capture, "", true, Summary{Original: int64(len(raw)), Comparable: true, Exit: 5, Failed: true})
		if s.Exit != 5 || !s.Failed {
			t.Fatalf("summary %+v", s)
		}
		if !strings.Contains(out.String(), "tokensaver: exit 5\n") {
			t.Fatalf("machine view lost the exit line: %q", out.String())
		}
	})
}

// A cut view of a failing command names the exit status and offers recall.
func TestCorrectnessCutViewShowsExitAndEvidence(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	raw := "keep1\n" + strings.Repeat("noise padding line here\n", 300) + "keep2\n"
	script := "printf %s '" + raw + "'; exit 7"
	s, err := Command(context.Background(), []string{shell, "-c", script}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 7 || !s.Failed {
		t.Fatalf("exit=%d failed=%t", s.Exit, s.Failed)
	}
	body := out.String()
	if !strings.Contains(body, "tokensaver: exit 7\n") {
		t.Fatalf("exit line missing from cut view:\n%s", body)
	}
	if !s.Stored || s.ID == "" || !strings.Contains(body, "tokensaver recall "+s.ID) {
		t.Fatalf("cut view did not offer recall: %q", body)
	}
	st := s.Evidence
	if st.Class != evidence.EvidencePreserving || !st.Truncated || st.Complete || !st.Recoverable || st.Warning() == "" {
		t.Fatalf("cut evidence %+v", st)
	}
	if !strings.Contains(st.Warning(), "recall") {
		t.Fatalf("warning must name the recall store: %q", st.Warning())
	}
	if s.Returned >= s.Original {
		t.Fatalf("no reduction: %+v", s)
	}
}

// Summary.Evidence marks a cut as truncated, and recoverable only when the
// raw output was actually stored.
func TestCorrectnessEvidenceTruncatedRecoverableOnlyWhenStored(t *testing.T) {
	needShell(t)
	raw := "keep1\n" + strings.Repeat("noise padding line here\n", 300) + "keep2\n"
	script := "printf %s '" + raw + "'"
	t.Run("stored cut", func(t *testing.T) {
		o, out, _ := testOptions(t)
		s, err := Command(context.Background(), []string{shell, "-c", script}, o)
		if err != nil {
			t.Fatal(err)
		}
		if !s.Stored || s.ID == "" {
			t.Fatalf("expected a stored entry: %+v", s)
		}
		if !strings.Contains(out.String(), "tokensaver recall "+s.ID) {
			t.Fatalf("stored cut has no hint: %q", out.String())
		}
		if !s.Evidence.Truncated || !s.Evidence.Recoverable || s.Evidence.Complete {
			t.Fatalf("stored cut evidence %+v", s.Evidence)
		}
		if _, loaded, err := o.Store.Load(s.ID); err != nil || string(loaded) != raw {
			t.Fatalf("stored entry mismatch: %v", err)
		}
	})
	t.Run("failed store falls back to raw", func(t *testing.T) {
		o, out, _ := testOptions(t)
		blocked := filepath.Join(t.TempDir(), "blocked")
		if err := os.WriteFile(blocked, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		o.Store = recall.Store{Dir: blocked}
		s, err := Command(context.Background(), []string{shell, "-c", script}, o)
		if err != nil {
			t.Fatal(err)
		}
		if out.String() != raw {
			t.Fatalf("failed store printed a cut view: %d bytes vs raw %d", out.Len(), len(raw))
		}
		if s.Stored || s.ID != "" {
			t.Fatalf("failed store reported stored: %+v", s)
		}
		if s.Evidence.Truncated || s.Evidence.Recoverable || !s.Evidence.Complete || s.Evidence.Warning() != "" {
			t.Fatalf("failed store evidence %+v", s.Evidence)
		}
	})
}
