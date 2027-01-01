package companion

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func withRunner(t *testing.T, fn func(args []string) (result, error)) {
	t.Helper()
	old := commandRunner
	oldPath := binaryPath
	binaryPath = func() (string, error) { return "/fake/tokensaver", nil }
	commandRunner = func(_ context.Context, _ string, args ...string) (result, error) { return fn(args) }
	t.Cleanup(func() { commandRunner = old })
	t.Cleanup(func() { binaryPath = oldPath })
}

func TestCommandsAndAllowLists(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name string
		run  func() (string, error)
		args []string
	}{
		{"doctor", func() (string, error) { return Doctor(root, true) }, []string{"doctor", "--root", root, "--inspect", "--no-cache", "--tray"}},
		{"profile", func() (string, error) { return Profile(root, "codex", true) }, []string{"config", "codex", "--stdio", "--root", root, "--batch-only"}},
		{"read", func() (string, error) { return Read(root, "src/main.go", "needle") }, []string{"read", "--root", root, "--quiet", "--match", "needle", "--", "src/main.go"}},
		{"analytics", func() (string, error) { return Analytics(root, "week") }, []string{"analytics", "--json", "--by", "tool", "--root", root, "--period", "week"}},
		{"global analytics", func() (string, error) { return Analytics("", "") }, []string{"analytics", "--json", "--by", "tool"}},
		{"brief", func() (string, error) { return Brief(root, "find the caller") }, []string{"brief", "--root", root, "--auto", "--task", "find the caller"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			withRunner(t, func(args []string) (result, error) {
				called = true
				if !reflect.DeepEqual(args, tc.args) {
					t.Fatalf("args = %#v, want %#v", args, tc.args)
				}
				return result{stdout: " clean output \n", stderr: "guide\n"}, nil
			})
			got, err := tc.run()
			if err != nil || got != " clean output \n" || !called {
				t.Fatalf("got %q, %v (called=%v)", got, err, called)
			}
		})
	}
}

func TestStartTrayReturnsGuide(t *testing.T) {
	withRunner(t, func(args []string) (result, error) {
		if !reflect.DeepEqual(args, []string{"tray"}) {
			t.Fatalf("args = %#v", args)
		}
		return result{stderr: "started\nConnect with config\n"}, nil
	})
	got, err := StartTray()
	if err != nil || got != "started\nConnect with config\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestInvalidInputsDoNotRunCommand(t *testing.T) {
	root := t.TempDir()
	calls := 0
	withRunner(t, func([]string) (result, error) { calls++; return result{}, nil })
	for _, run := range []func() (string, error){
		func() (string, error) { return Doctor("relative", false) },
		func() (string, error) { return Profile(root, "unknown", false) },
		func() (string, error) { return Profile(root, "all", false) },
		func() (string, error) { return Read(root, "../outside", "") },
		func() (string, error) { return Read(root, filepath.Join(root, "file"), "") },
		func() (string, error) { return Analytics(root, "yesterday") },
		func() (string, error) { return Brief(root, "  ") },
	} {
		if _, err := run(); err == nil {
			t.Fatal("expected input validation error")
		}
	}
	if calls != 0 {
		t.Fatalf("runner called %d times", calls)
	}
}

func TestErrorsAreScrubbedAndBounded(t *testing.T) {
	withRunner(t, func([]string) (result, error) {
		return result{}, errors.New("token=abc123 password:xyz Authorization: Bearer long-secret-value https://user:pw@example.test")
	})
	_, err := Version()
	if err == nil || strings.Contains(err.Error(), "abc123") || strings.Contains(err.Error(), "xyz") || strings.Contains(err.Error(), "long-secret-value") || strings.Contains(err.Error(), ":pw@") {
		t.Fatalf("unfiltered error: %v", err)
	}
	if got := scrubError(strings.Repeat("x", 5000)); len(got) > 4096+len("…") {
		t.Fatalf("error length = %d", len(got))
	}
}

func TestCappedBuffer(t *testing.T) {
	var b cappedBuffer
	b.limit = 4
	if n, err := b.Write([]byte("abcdef")); n != 6 || err != nil || b.String() != "abcd" || !b.overflow {
		t.Fatalf("buffer=%q n=%d err=%v overflow=%v", b.String(), n, err, b.overflow)
	}
}

func TestSuccessfulOutputIsExact(t *testing.T) {
	want := "\n  token=ordinary document text  \n" + strings.Repeat("large ", 900)
	got, err := output(result{stdout: want}, nil)
	if err != nil || got != want {
		t.Fatalf("output changed: len(got)=%d len(want)=%d err=%v", len(got), len(want), err)
	}
}

func TestValidRelativePath(t *testing.T) {
	for _, path := range []string{"a.go", "src/a.go", "nested/../file"} {
		if !validRelativePath(path) {
			t.Errorf("validRelativePath(%q) = false", path)
		}
	}
	for _, path := range []string{"", ".", "..", "../secret", "/tmp/file"} {
		if validRelativePath(path) {
			t.Errorf("validRelativePath(%q) = true", path)
		}
	}
}
