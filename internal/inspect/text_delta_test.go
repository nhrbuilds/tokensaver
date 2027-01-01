package inspect

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestTextDeltaIndex(t *testing.T) {
	synctest.Test(t, testTextDeltaIndex)
}

func testTextDeltaIndex(t *testing.T) {
	store := cache.Store{Dir: filepath.Join(t.TempDir(), "hashes"), TTL: time.Minute}
	limits := condense.Limits{Chars: 1000, Lines: 100}
	call := func(text, since string) string {
		t.Helper()
		reply, err := TextDelta(text, since, "selection", store, limits)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	source := strings.Repeat("some private source text\r\n", 12) + "original"
	full := call(source, "delta")
	tag, body, ok := strings.Cut(full, " full\n")
	if !ok || body != source {
		t.Fatal(full)
	}
	if got := call(source, tag); got != "delta unchanged\n" {
		t.Fatal(got)
	}
	files, err := os.ReadDir(store.Dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	data, err := os.ReadFile(filepath.Join(store.Dir, files[0].Name()))
	if err != nil || strings.Contains(string(data), "private source") {
		t.Fatal(err, string(data))
	}
	modified := strings.TrimSuffix(source, "original") + "<訂正>&"
	got := call(modified, tag)
	if !strings.HasSuffix(got, " edits\n"+`[[13,1,"<訂正>&"]]`) {
		t.Fatal(got)
	}
	// A different caller displaced this base. Do not reuse its line numbers.
	if got := call(source, tag); got != full {
		t.Fatal(got)
	}
	time.Sleep(store.TTL)
	if got := call(source, tag); got != full {
		t.Fatal(got)
	}
	key := cache.Key("text-delta-v1", "selection")
	if err := store.Put(key, cache.Record{Text: base64.StdEncoding.EncodeToString(make([]byte, 32))}); err != nil {
		t.Fatal(err)
	}
	if got := call(source, tag); got != full {
		t.Fatal(got)
	}
	if n, _, err := store.Scan(true); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if got := call(source, tag); got != full {
		t.Fatal(got)
	}
	if got := call("", tag); !strings.HasSuffix(got, " full\n") {
		t.Fatal(got)
	}
}

func TestTextDeltaRejectsInvalidResults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hashes")
	store := cache.Store{Dir: dir, TTL: time.Minute}
	l := condense.Limits{Chars: 80, Lines: 3}
	for _, tag := range []string{"", "view", "delta:", "delta:" + strings.Repeat("a", 43), "delta:" + strings.Repeat("x", 44)} {
		if _, err := TextDelta("a", tag, "scope", store, l); err == nil {
			t.Fatal(tag)
		}
	}
	if _, err := TextDelta("\xff", "delta", "scope", store, l); err == nil {
		t.Fatal("invalid UTF-8")
	}
	for _, text := range []string{"1\n2\n3\n", strings.Repeat("x", 40), strings.Repeat("x", 100)} {
		if _, err := TextDelta(text, "delta", "scope", store, l); !errors.Is(err, ErrBudget) {
			t.Fatal(text, err)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
