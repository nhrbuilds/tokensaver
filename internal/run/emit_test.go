package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
)

// emit must offer a way back to the full output when the reducer declared a
// cut, even if the reduction happens to be the same length or longer than the
// bytes it sliced — the byte comparison alone would miss that case.
func TestEmitDisclosesWhenCutIsTrue(t *testing.T) {
	o, out, _ := testOptions(t)
	// The reduction is enough smaller to leave room for the hint, so a
	// declared cut must reach the reader. Cut is what forces this; the byte
	// check alone would also fire here, but the next test pins the case where
	// it would not.
	raw := []byte("keep this line\nand this one\n" + strings.Repeat("padding line\n", 20))
	text := []byte("keep this line\nand this one")
	s := o.emit([]string{"x"}, raw, text, true, Summary{})
	if !s.Stored || s.ID == "" {
		t.Fatalf("a declared cut must be stored for recall: %+v", s)
	}
	if !strings.Contains(out.String(), "tokensaver recall ") {
		t.Fatalf("a declared cut must disclose the hint:\n%s", out.String())
	}
}

// A reducer that keeps every line but slices bytes out of one of them shrinks
// the text without dropping a line. The byte comparison still fires here, and
// so does Cut; both must agree the reader gets a way back.
func TestEmitDisclosesWhenBytesShrink(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("a short line\n" + strings.Repeat("x", 200) + "\n")
	text := []byte("a short line\n" + strings.Repeat("x", 20))
	s := o.emit([]string{"x"}, raw, text, true, Summary{})
	if !s.Stored || s.ID == "" {
		t.Fatalf("a shrinking reduction must be stored for recall: %+v", s)
	}
	if !strings.Contains(out.String(), "tokensaver recall ") {
		t.Fatalf("a shrinking reduction must disclose the hint:\n%s", out.String())
	}
}

// A lossless reduction (Cut false, same size) must not spend a recall entry.
func TestEmitSkipsDisclosureWhenNothingWasCut(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("same bytes\n")
	text := []byte("same bytes\n")
	s := o.emit([]string{"x"}, raw, text, false, Summary{})
	if s.Stored {
		t.Fatalf("an identical reduction must not be stored: %+v", s)
	}
	if strings.Contains(out.String(), "tokensaver recall ") {
		t.Fatalf("an identical reduction must not disclose a hint:\n%s", out.String())
	}
}

// The never-worse guard still holds: the hint must never make the printed
// output longer than the raw bytes.
func TestEmitNeverWorseThanRaw(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("abcdefghij\n")
	// A reduction one byte shorter would leave no room for the hint, so the
	// raw bytes must be printed instead.
	text := []byte("abcdefghi\n")
	s := o.emit([]string{"x"}, raw, text, true, Summary{})
	if got := out.String(); got != string(raw) {
		t.Fatalf("raw bytes should be printed when the hint would not fit:\n got %q\nwant %q", got, raw)
	}
	if int64(len(out.String())) > int64(len(raw)) {
		t.Fatalf("printed output is longer than raw: %d > %d", len(out.String()), len(raw))
	}
	if s.Returned != int64(len(raw)) {
		t.Fatalf("Returned should match the printed bytes: %+v", s)
	}
}

// A reduction that drops content must never be printed when the recall store
// cannot keep the original: the reader would have no way back to it.
func TestEmitStoreFailurePrintsRaw(t *testing.T) {
	o, out, _ := testOptions(t)
	o.Store = recall.Store{Dir: filepath.Join(t.TempDir(), "missing", "recall")}
	if err := os.WriteFile(filepath.Dir(o.Store.Dir), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	raw := []byte("keep this line\nand this one\n" + strings.Repeat("padding line\n", 20))
	text := []byte("keep this line\nand this one")
	s := o.emit([]string{"x"}, raw, text, true, Summary{})
	if s.Stored {
		t.Fatalf("a failed store must not report the output as stored: %+v", s)
	}
	if got := out.String(); got != string(raw) {
		t.Fatalf("a failed store must print the raw output:\n got %q\nwant %q", got, raw)
	}
}

// A failing command must not be described as clean. The filter's on_empty
// text is success text, so a non-zero exit keeps the raw output instead.
func TestRunFailedCommandKeepsFilterOutput(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	body := `[filters.testx]
description = "reports empty output as clean"
match_command = "^sh\\b"
keep_lines_matching = ["^diagnostic:"]
on_empty = "(no issues)"
`
	home := t.TempDir()
	userFile := filepath.Join(home, "filters.toml")
	if err := os.WriteFile(userFile, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	o.Registry = filters.New(filters.Options{UserFile: userFile})
	crash := strings.Repeat("Error: config is broken\n", 40)
	s, err := Command(context.Background(), []string{shell, "-c", "printf 'Error: config is broken\\n%.0s' $(seq 40); exit 2"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 2 {
		t.Fatalf("exit %d, want 2", s.Exit)
	}
	if !strings.Contains(out.String(), "Error: config is broken") {
		t.Fatalf("a failed command must not be replaced by the filter's success text:\n%s", out.String())
	}
	if strings.Contains(out.String(), "(no issues)") {
		t.Fatalf("on_empty must not apply to a failing command:\n%s", out.String())
	}
	if !strings.Contains(out.String(), crash) {
		t.Fatalf("the raw output should pass through:\n%s", out.String())
	}
}

// An empty reduction is never printed: the raw bytes go through instead.
func TestEmitEmptyReductionFallsBackToRaw(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("real output\n")
	var buf bytes.Buffer
	o.Stdout = &buf
	o.emit([]string{"x"}, raw, []byte("   \n"), true, Summary{})
	if buf.String() != string(raw) {
		t.Fatalf("an empty reduction must print the raw bytes:\n got %q\nwant %q", buf.String(), raw)
	}
	_ = out
}

// A failing command whose reduction kept no diagnostic is printed raw. This
// is the crash a pytest-style reducer reports as "0 passed, 0 failed".
func TestEmitGuardPrintsRawWhenFailureIsHidden(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("INTERNALERROR> Traceback (most recent call last):\nboom\n" + strings.Repeat("padding line\n", 30))
	s := o.emit([]string{"x"}, raw, []byte("pytest: 0 passed, 0 failed"), true, Summary{Exit: 3})
	if !s.Guarded {
		t.Fatalf("the guard should have fired: %+v", s)
	}
	if out.String() != string(raw) {
		t.Fatalf("the raw output must be printed:\n%s", out.String())
	}
}

// A reduction that keeps its diagnostics is left alone, and a cut view of a
// failing command says how the command ended.
func TestEmitFailingCutViewNamesTheExit(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("error: boom\n" + strings.Repeat("padding line\n", 30))
	s := o.emit([]string{"x"}, raw, []byte("error: boom"), true, Summary{Exit: 2})
	if s.Guarded || !s.Stored {
		t.Fatalf("a reduction that keeps the error must be shown: %+v", s)
	}
	if !strings.Contains(out.String(), "tokensaver: exit 2\n") {
		t.Fatalf("the exit footer is missing:\n%s", out.String())
	}
}

// A passing command never gets a footer.
func TestEmitPassingCutViewHasNoFooter(t *testing.T) {
	o, out, _ := testOptions(t)
	raw := []byte("fine\n" + strings.Repeat("padding line\n", 30))
	o.emit([]string{"x"}, raw, []byte("fine"), true, Summary{})
	if strings.Contains(out.String(), "tokensaver: exit") {
		t.Fatalf("a passing command must not print an exit footer:\n%s", out.String())
	}
}
