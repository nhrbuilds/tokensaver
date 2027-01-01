package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"tokensaver/internal/guard"
	"tokensaver/internal/recall"
)

func TestRecallPathsAfter(t *testing.T) {
	home := tempHome(t)
	store := recall.Store{Dir: filepath.Join(home, ".tokensaver", "recall")}
	data := strings.Repeat("src/widgets/日本語.ts\nsrc/widgets/index.ts\n", 50) + "README.md\n"
	id, err := store.Save(recall.Entry{}, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) string {
		t.Helper()
		return runCLI(t, func() error { return recallCommand(args) })
	}
	if got := call("--paths-after", "0", id); !guard.SamePaths([]byte(data), []byte(got)) {
		t.Fatal(got)
	}
	tail := strings.TrimPrefix(data, "src/widgets/日本語.ts\n")
	if got := call(id, "--paths-after=1"); !guard.SamePaths([]byte(tail), []byte(got)) {
		t.Fatal(got)
	}
	if got := call(id, "--paths-after", "100"); got != "README.md\n" {
		t.Fatal(got)
	}
	if got := call(id, "--paths-after", "101"); got != "" {
		t.Fatal(got)
	}
	for _, args := range [][]string{
		{id, "--paths-after", "102"}, {id, "--paths-after", "-1"},
		{id, "--paths-after", "0", "--head", "1"}, {"--paths-after", "0", "--clear"},
		{"--paths-after", "0", "--list"},
	} {
		if err := recallCommand(args); err == nil {
			t.Fatal(args)
		}
	}
	if got := call(id); got != data {
		t.Fatal("plain recall changed")
	}
}

func TestSelectLines(t *testing.T) {
	data := []byte("a\nb\nc\nd\ne")
	if got := string(selectLines(data, 2, 0, nil)); got != "a\nb" {
		t.Fatalf("head: %q", got)
	}
	if got := string(selectLines([]byte("a\nb\nc\n"), 2, 0, nil)); got != "a\nb\n" {
		t.Fatalf("head keeps a present final newline: %q", got)
	}
	if got := string(selectLines(data, 0, 2, nil)); got != "d\ne" {
		t.Fatalf("tail keeps the missing final newline: %q", got)
	}
	if got := string(selectLines(data, 2, 2, nil)); got != "a\nb" {
		t.Fatalf("tail applies after head: %q", got)
	}
	if got := selectLines(data, 0, 0, nil); string(got) != "a\nb\nc\nd\ne" {
		t.Fatalf("no selection returns the stored bytes: %q", got)
	}
	// A trailing blank line is real content, not a split artifact.
	if got := string(selectLines([]byte("a\n\n"), 0, 0, nil)); got != "a\n\n" {
		t.Fatalf("trailing blank line: %q", got)
	}
	re := regexp.MustCompile("^[bd]")
	if got := string(selectLines(data, 0, 0, re)); got != "b\nd" {
		t.Fatalf("grep: %q", got)
	}
	if got := selectLines(data, 10, 0, nil); string(got) != string(data) {
		t.Fatalf("out-of-range head keeps everything: %q", got)
	}
	if got := selectLines(data, 1, 0, regexp.MustCompile("^zzz")); got != nil {
		t.Fatalf("no matching lines: %q", got)
	}
}

func TestRecallRoundTripThroughTheStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	store := recall.Store{Dir: filepath.Join(home, "recall")}
	raw := strings.Repeat("stored line\n", 500)
	id, err := store.Save(recall.Entry{Command: []string{"tool", "arg"}, Dir: "/work", Exit: 2}, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	e, got, err := store.Load(id)
	if err != nil || string(got) != raw {
		t.Fatalf("round trip: %v", err)
	}
	if e.Exit != 2 || len(e.Command) != 2 || e.Dir != "/work" || e.Original != int64(len(raw)) {
		t.Fatalf("entry metadata: %+v", e)
	}
	if e.ID != id || len(id) != 12 {
		t.Fatalf("id %q", id)
	}
	entries, err := store.List()
	if err != nil || len(entries) != 1 || entries[0].ID != id {
		t.Fatalf("list: %+v %v", entries, err)
	}
	if n, err := store.Clear(); err != nil || n != 1 {
		t.Fatalf("clear: %d %v", n, err)
	}
	if _, _, err := store.Load(id); err == nil {
		t.Fatal("entry survived clear")
	}
}

func TestRecallRejectsTooLargeOutput(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	store := recall.Store{Dir: filepath.Join(home, "recall")}
	if _, err := store.Save(recall.Entry{}, make([]byte, recall.MaxBytes+1)); err != recall.ErrTooLarge {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
	// The limit itself still fits.
	if _, err := store.Save(recall.Entry{}, make([]byte, recall.MaxBytes)); err != nil {
		t.Fatal(err)
	}
}

func TestRecallRejectsInvalidIDs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	store := recall.Store{Dir: filepath.Join(home, "recall")}
	for _, id := range []string{"", "short", strings.Repeat("g", 12), "../" + strings.Repeat("a", 8)} {
		if _, _, err := store.Load(id); err == nil {
			t.Fatalf("accepted id %q", id)
		}
	}
	if err := os.MkdirAll(store.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Traversal must never leave the directory.
	if _, _, err := store.Load("../../etc/passwd"); err == nil {
		t.Fatal("traversal id accepted")
	}
}

func TestRecallMaxCharsKeepsUTF8Valid(t *testing.T) {
	home := tempHome(t)
	store := recall.Store{Dir: filepath.Join(home, ".tokensaver", "recall")}
	id, err := store.Save(recall.Entry{Command: []string{"sh"}}, []byte("abé🙂cd"))
	if err != nil {
		t.Fatal(err)
	}
	// 4 bytes lands in the middle of the 4-byte emoji; the cut must back off
	// to the rune boundary instead of emitting broken UTF-8.
	out := runCLI(t, func() error { return recallCommand([]string{id, "--max-chars", "4"}) })
	if out != "abé" {
		t.Fatalf("got %q, want %q", out, "abé")
	}
	if !utf8.ValidString(out) {
		t.Fatalf("output is not valid UTF-8: %q", out)
	}
}
