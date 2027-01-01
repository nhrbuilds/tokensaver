package inspect

import (
	"crypto/sha256"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"tokensaver/internal/cache"
)

func TestLineDeltaSkipsVolatileRows(t *testing.T) {
	synctest.Test(t, testLineDeltaSkipsVolatileRows)
}

func testLineDeltaSkipsVolatileRows(t *testing.T) {
	store := cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute}
	body := strings.Repeat("retained text\n", 12)
	call := func(tag, value string) string {
		t.Helper()
		text, err := LineDelta(body+value, tag, "query", store)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	first := "password=synthetic-value-for-checks"
	second := "password=synthetic-next-value-of-another-length"
	raw := call("lines", first)
	tag, data, ok := strings.Cut(raw, " full 13\n")
	if !ok || data != body+first {
		t.Fatal(raw)
	}
	if _, ok := DeltaBase(tag); ok {
		t.Fatal("accepted a partial index as a complete delta")
	}
	if _, ok := LineBase("delta:" + strings.TrimPrefix(tag, "lines:")); ok {
		t.Fatal("accepted ordinary delta")
	}
	key := cache.Key("text-lines-v1", "query")
	inspect := func() string {
		r, ok := store.Get(key)
		if !ok || r.Original != int64(len(body)) {
			t.Fatal("stored volatile size or missing record")
		}
		b, err := base64.StdEncoding.DecodeString(r.Text)
		if err != nil || len(b) != 13*sha256.Size || string(b[12*sha256.Size:]) != strings.Repeat("\x00", sha256.Size) {
			t.Fatal("unexpected indexed content")
		}
		return r.Text
	}
	stored := inspect()
	for _, value := range []string{first, second, first} {
		out := call(tag, value)
		if out != tag+" edits 13\n"+`[[13,1,"`+value+`"]]` || inspect() != stored {
			t.Fatal(out)
		}
	}
	nonsensitive := call(tag, "clear")
	if !strings.HasSuffix(nonsensitive, ` edits`+"\n"+`[[13,1,"clear"]]`) {
		t.Fatal(nonsensitive)
	}
	plain, _, _ := strings.Cut(nonsensitive, " ")
	if call(plain, "clear") != "lines unchanged\n" {
		t.Fatal("missed exact reuse")
	}
	if got := call(plain, second); !strings.Contains(got, " edits 13\n") || !strings.Contains(got, second) {
		t.Fatal(got)
	}
	// Check both sides of expiry without depending on the host clock resolution.
	time.Sleep(store.TTL - time.Nanosecond)
	inspect()
	time.Sleep(time.Nanosecond)
	if call(tag, first) != raw {
		t.Fatal("expired base reused")
	}
}

func TestLineDeltaBlocks(t *testing.T) {
	source := "header\n" + strings.Repeat("src/long/directory/file.go:日本語 @\r\n", 30) + "src/long/directory/file.go:@tail"
	packed, ok := prefixBlocks(source)
	if !ok || !strings.Contains(packed, "@31 src/long/directory/file.go:\n") || !matchesBlocks(packed, source) {
		t.Fatal(packed)
	}
	for _, bad := range []string{"@3 x\n", strings.Replace(packed, "@31", "@32", 1), packed + "\n", strings.Replace(packed, "日本", "ZZ", 1)} {
		if matchesBlocks(bad, source) {
			t.Fatal("verified damaged block")
		}
	}
	if _, ok := prefixBlocks(source + "\n@marker\n"); ok {
		t.Fatal("marker collision")
	}
	if _, ok := groupedEdits([]Edit{{Insert: source}, {Insert: "@unsafe"}}); ok {
		t.Fatal("mixed literal marker")
	}
	store := cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute}
	text, err := LineDelta(source, "lines", "scope", store)
	tag, got, found := strings.Cut(text, " blocks\n")
	if err != nil || !found || got != packed {
		t.Fatal(text, err)
	}
	// A different scope cannot supply the previous body.
	if other, err := LineDelta(source, tag, "other", store); err != nil || other != text {
		t.Fatal(other, err)
	}
}
