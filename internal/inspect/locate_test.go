package inspect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestVisitMatchesScope(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"src/a.ts", "src/b.js", "src/.hide.ts", "src/c.json", "src/vendor/other.ts", "src/.git/b.ts", "src/node_modules/dist/dep.ts", "src/obj/b.ts", "src/target/c.ts", "src/__pycache__/d.ts"} {
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("absent\r\nxxy\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var paths []string
	visit := func(path string, n int, line []byte, ids []int) error {
		if n != 2 || string(line) != "xxy" || !slices.Equal(ids, []int{0, 2}) {
			t.Fatal(n, string(line), ids)
		}
		paths = append(paths, path)
		return nil
	}
	invalid := []string{"..", "src/..", "/src", "src//a", "src/a.ts", "src/.git", "src/vendor", "src\\other", "unknown"}
	if os.Symlink(filepath.Join(dir, "src"), filepath.Join(dir, "link")) == nil {
		invalid = append(invalid, "link")
	}
	terms := []string{"x", "X", "xy"}
	for _, p := range invalid {
		if VisitMatches(t.Context(), root, p, "ts", false, terms, visit) == nil {
			t.Errorf("accepted %q", p)
		}
	}
	for _, deps := range []bool{false, true} {
		paths = nil
		if err := VisitMatches(t.Context(), root, ".", "ts", deps, terms, visit); err != nil {
			t.Fatal(err)
		}
		want := []string{"src/a.ts"}
		if deps {
			want = append(want, "src/node_modules/dist/dep.ts", "src/obj/b.ts", "src/target/c.ts", "src/vendor/other.ts")
		}
		if !slices.Equal(paths, want) {
			t.Fatal(paths)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(VisitMatches(ctx, root, "src", "", false, terms, visit), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}
