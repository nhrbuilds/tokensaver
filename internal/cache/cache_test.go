package cache

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func TestLifecycle(t *testing.T) {
	synctest.Test(t, testLifecycle)
}

func testLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	s := Store{dir, time.Minute}
	k := Key("read", "a", 1)
	if _, ok := s.Get(k); ok {
		t.Fatal("unexpected hit")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("created on miss")
	}
	if err := s.Put(k, Record{Text: "value"}); err != nil {
		t.Fatal(err)
	}
	if r, ok := s.Get(k); !ok || r.Text != "value" {
		t.Fatal(r)
	}
	if _, ok := s.Get(Key("read", "a", 2)); ok {
		t.Fatal("stale")
	}
	time.Sleep(s.TTL)
	if _, ok := s.Get(k); ok {
		t.Fatal("expired")
	}
	for _, file := range []string{s.path(Key("another")), filepath.Join(dir, "notes")} {
		if err := os.WriteFile(file, []byte("mine"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if n, size, err := s.Scan(true); err != nil || n != 1 || size == 0 {
		t.Fatal(n, size, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestConcurrent(t *testing.T) {
	s := Store{filepath.Join(t.TempDir(), "cache"), time.Minute}
	for range 8 {
		t.Run("put", func(t *testing.T) {
			t.Parallel()
			k := Key("same")
			if err := s.Put(k, Record{Text: "ok"}); err != nil {
				t.Fatal(err)
			}
			if r, ok := s.Get(k); !ok || r.Text != "ok" {
				t.Fatal(r)
			}
		})
	}
}
