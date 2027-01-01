package inspect

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

var budget = condense.Limits{Chars: 8000, Lines: 200}

func project(t *testing.T) (*os.Root, cache.Store) {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Hour}
}

func write(t *testing.T, r *os.Root, path, content string) {
	t.Helper()
	if err := r.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	// All fixture rewrites intentionally share the same timestamp.
	epoch := time.Unix(1234567890, 0)
	if err := r.Chtimes(path, epoch, epoch); err != nil {
		t.Fatal(err)
	}
}

func apply(old string, edits []Edit) string {
	lines := split(old)
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		a := e.At - 1
		tail := append(split(e.Insert), lines[a+e.Delete:]...)
		lines = append(lines[:a], tail...)
	}
	return strings.Join(lines, "")
}
func TestReconstruct(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 23))
	random := func() string {
		var b strings.Builder
		for n := rng.IntN(60); n > 0; n-- {
			b.WriteString([]string{"\n", "duplicate\r\n", "🍵\n", "duplicate\n", "same\n", "{}\n", "last"}[rng.IntN(7)])
		}
		return b.String()
	}
	hashes := func(text string) []digest {
		var ids []digest
		for _, s := range split(text) {
			ids = append(ids, sha256.Sum256([]byte(s)))
		}
		return ids
	}
	for range 5000 {
		old, now := random(), random()
		a, b, lines := hashes(old), hashes(now), split(now)
		if short := shortChanges(a, b, lines); short != nil {
			if !exactChanges(a, b, lines, short) || apply(old, short) != now {
				t.Fatalf("short diff: %q -> %q: %v", old, now, short)
			}
		} else if old != now && len(a)+len(b) <= 64 {
			t.Fatal("missing short script")
		}
		edits := changes(a, b, lines)
		if !exactChanges(a, b, lines, edits) {
			t.Fatal("valid edit rejected")
		}
		if got := apply(old, edits); got != now {
			t.Fatalf("%q -> %q: %v gave %q", old, now, edits, got)
		}
	}
}
func TestSnapshot(t *testing.T) {
	synctest.Test(t, testSnapshot)
}

func testSnapshot(t *testing.T) {
	r, store := project(t)
	ctx := context.Background()
	get := func(since string) Snapshot {
		t.Helper()
		encoded, err := ReadSnapshot(ctx, r, "file", since, store, budget)
		if err != nil {
			t.Fatal(err)
		}
		var s Snapshot
		if err = json.Unmarshal([]byte(encoded), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "source line %03d\r\n", i)
	}
	old := b.String()
	write(t, r, "file", old)
	initial := get("")
	if initial.Full == nil || *initial.Full != old {
		t.Fatal(initial)
	}
	if !get(initial.Revision).Unchanged {
		t.Fatal("unchanged file")
	}
	now := strings.NewReplacer("010", "abc", "090", "def").Replace(old)
	write(t, r, "file", now)
	result := get(initial.Revision)
	if result.Base != initial.Revision || len(result.Edits) != 2 || apply(old, result.Edits) != now {
		t.Fatal(result)
	}
	if _, err := ReadSnapshot(ctx, r, "file", "", store, condense.Limits{Chars: 60, Lines: 5}); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	time.Sleep(store.TTL)
	if s := get(initial.Revision); s.Full == nil || *s.Full != now {
		t.Fatal("expired base")
	}
	key := cache.Key("snapshot-v1", r.Name(), "file", initial.Revision)
	if err := store.Put(key, cache.Record{Text: "corrupt"}); err != nil {
		t.Fatal(err)
	}
	if s := get(initial.Revision); s.Full == nil || *s.Full != now {
		t.Fatal("corrupt base")
	}
	for _, path := range []string{"../outside", "binary"} {
		write(t, r, "binary", "x\x00y")
		if _, err := ReadSnapshot(ctx, r, path, "", store, budget); err == nil {
			t.Fatal(path)
		}
	}
	if err := r.Remove("file"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSnapshot(ctx, r, "file", result.Revision, store, budget); err == nil {
		t.Fatal("served deleted file")
	}
}

func TestIndex(t *testing.T) {
	r, store := project(t)
	ctx := context.Background()
	code := "package p\n// func Ghost() {}\ntype Box[T any] struct{}\n// Read returns a value.\nfunc (b *Box[T]) Read() int {return 1}\n"
	write(t, r, "a.go", code)
	write(t, r, "b.go", "package p\nfunc Read() string {return \"func Ghost()\"}")
	if err := r.Mkdir("vendor", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, r, "vendor/bad.go", "invalid")
	for _, n := range []string{"1", "2"} {
		write(t, r, "a.go", strings.Replace(code, "return 1", "return "+n, 1))
		for range 2 {
			got, err := IndexGo(ctx, r, "Read", true, &store, budget)
			if err != nil || !strings.Contains(got, "(*Box[T]).Read") || !strings.Contains(got, "return "+n) || !strings.Contains(got, "func Read() string") || !strings.Contains(got, "// Read returns") {
				t.Fatal(got, err)
			}
		}
	}
	if _, err := IndexGo(ctx, r, "Ghost", false, nil, budget); err == nil {
		t.Fatal("matched a comment")
	}
	if s, err := IndexGo(ctx, r, "Read", true, nil, condense.Limits{Chars: 100, Lines: 2}); s != "" || !errors.Is(err, ErrBudget) {
		t.Fatal(s, err)
	}
	write(t, r, "invalid.go", "not Go")
	if s, err := IndexGo(ctx, r, "Read", true, nil, budget); err == nil || s != "" {
		t.Fatal("reported a partial index")
	}
}

func TestShiftedRepeatedSource(t *testing.T) {
	root, store := project(t)
	initial := "previous heading\n" + strings.Repeat("  <Item value={x && y} />\n", 120) + "return old\n"
	write(t, root, "rows.tsx", initial)
	data, err := ReadSnapshot(t.Context(), root, "rows.tsx", "", store, budget)
	if err != nil || !strings.Contains(data, "<Item value={x && y} />") {
		t.Fatalf("snapshot: %v", err)
	}
	var first Snapshot
	if err := json.Unmarshal([]byte(data), &first); err != nil || first.Full == nil || *first.Full != initial {
		t.Fatal(err)
	}
	updated := "heading\n" + strings.TrimSuffix(strings.TrimPrefix(initial, "previous heading\n"), "return old\n") + "return new\n"
	write(t, root, "rows.tsx", updated)
	delta, err := ReadSnapshot(t.Context(), root, "rows.tsx", first.Revision, store, condense.Limits{Chars: 400, Lines: 2})
	if err != nil {
		t.Fatal(err)
	}
	var next Snapshot
	if err := json.Unmarshal([]byte(delta), &next); err != nil || next.Base != first.Revision || len(next.Edits) != 2 || apply(initial, next.Edits) != updated {
		t.Fatal(delta, err)
	}
	a := []digest{sha256.Sum256([]byte("old\n"))}
	b := []digest{sha256.Sum256([]byte("new\n"))}
	for _, bad := range [][]Edit{nil, {{At: 1, Delete: 1, Insert: "bad\n"}}, {{At: 1, Delete: 2, Insert: "new\n"}}, {{At: 2, Insert: "new\n"}}} {
		if exactChanges(a, b, []string{"new\n"}, bad) {
			t.Fatal("mismatched edit accepted", bad)
		}
	}
}
