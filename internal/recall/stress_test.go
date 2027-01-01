package recall

import (
	"bytes"
	"os"
	"sync"
	"testing"
)

// Stress: more writers than MaxEntries. Eviction must keep the store
// consistent, and every listed entry must still load.
func TestStressConcurrentSavesAndEviction(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	var wg sync.WaitGroup
	for i := 0; i < 300; i++ {
		wg.Go(func() {
			payload := bytes.Repeat([]byte("payload-"), 100)
			if _, err := store.Save(Entry{Command: []string{"sh"}, Dir: t.TempDir()}, payload); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) > MaxEntries {
		t.Fatalf("%d entries exceed the %d cap", len(list), MaxEntries)
	}
	if len(list) == 0 {
		t.Fatal("store is empty after 300 saves")
	}
	for _, e := range list {
		if _, _, err := store.Load(e.ID); err != nil {
			t.Errorf("entry %s does not load: %v", e.ID, err)
		}
	}
}

func TestStressCorruptFiles(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	id, err := store.Save(Entry{Command: []string{"sh"}}, []byte("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	// Truncated gzip data must error, never panic or return partial output.
	data, err := os.ReadFile(store.dataPath(id))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.dataPath(id), data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(id); err == nil {
		t.Fatal("corrupt entry loaded without error")
	}
	// A record whose size disagrees with the data must be rejected.
	id2, err := store.Save(Entry{Command: []string{"sh"}}, []byte("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.jsonPath(id2), []byte(`{"id":"`+id2+`","original_bytes":999}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(id2); err == nil {
		t.Fatal("inconsistent entry loaded without error")
	}
	// An orphaned data file without a record is invisible and prunable.
	if err := os.WriteFile(store.dataPath("aaaaaaaaaaaa"), []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.ID == "aaaaaaaaaaaa" {
			t.Fatal("orphan appeared in the listing")
		}
	}
}

func TestStressEmptyAndOversizedSaves(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	id, err := store.Save(Entry{Command: []string{"sh"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, out, err := store.Load(id); err != nil || len(out) != 0 {
		t.Fatalf("empty entry: %d bytes, %v", len(out), err)
	}
	if _, err := store.Save(Entry{}, bytes.Repeat([]byte("x"), MaxBytes+1)); err != ErrTooLarge {
		t.Fatalf("oversized save: %v", err)
	}
	// Exactly MaxBytes must be accepted.
	if _, err := store.Save(Entry{}, bytes.Repeat([]byte("x"), MaxBytes)); err != nil {
		t.Fatal(err)
	}
}
