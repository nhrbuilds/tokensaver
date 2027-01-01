package recall

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func seededRecallBytes(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Intn(256))
	}
	return b
}

// Every secret-free payload must survive Save and Load byte for byte: binary
// data, CRLF, Unicode, a multi-megabyte entry and an entry at the size limit.
func TestRoundTripSaveLoadExact(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	var large strings.Builder
	for i := 0; large.Len() < 2<<20; i++ {
		fmt.Fprintf(&large, "line-%06d xxxxxxxx\n", i)
	}
	largeBytes := []byte(large.String())[:2<<20]

	payloads := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"binary-all-bytes", bytes.Repeat(all, 4)},
		{"seeded-random", seededRecallBytes(7, 128<<10)},
		{"crlf", []byte("one\r\ntwo\r\n\r\nthree\r\n")},
		{"unicode", []byte("e\u0301 cafe\u0301 \u6f22\u5b57 \U0001f642\n\x00nul\n")},
		{"invalid-utf8", []byte("bad \xff\xfe utf8\n")},
		{"large-2mib", largeBytes},
		{"size-limit", bytes.Repeat([]byte("x"), MaxBytes)},
	}
	store := Store{Dir: t.TempDir()}
	seen := map[string]bool{}
	for _, p := range payloads {
		t.Run(p.name, func(t *testing.T) {
			if !bytes.Equal(p.data, redactBody(p.data)) {
				t.Fatalf("fixture is not secret-free; pick different data")
			}
			argv := []string{"echo", "plain", p.name}
			id, err := store.Save(Entry{Command: argv, Dir: "/some/dir", Exit: 0}, p.data)
			if err != nil {
				t.Fatal(err)
			}
			if len(id) != IDLength || !validID(id) {
				t.Fatalf("malformed id %q", id)
			}
			if seen[id] {
				t.Fatalf("duplicate id %q", id)
			}
			seen[id] = true
			e, out, err := store.Load(id)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, p.data) {
				t.Fatalf("round trip differs: got %d bytes want %d", len(out), len(p.data))
			}
			if e.ID != id || e.Original != int64(len(p.data)) || e.Stored != int64(len(out)) {
				t.Fatalf("entry fields wrong: %+v (len %d)", e, len(p.data))
			}
			if e.Created.IsZero() {
				t.Fatal("entry has no created timestamp")
			}
			if len(e.Command) != len(argv) || e.Command[0] != argv[0] || e.Dir != "/some/dir" {
				t.Fatalf("entry metadata changed: %+v", e)
			}
		})
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(payloads) {
		t.Fatalf("listed %d entries, want %d", len(list), len(payloads))
	}
}

func TestStoreListClearAndLimits(t *testing.T) {
	missing := Store{Dir: filepath.Join(t.TempDir(), "absent", "recall")}
	if list, err := missing.List(); err != nil || list != nil {
		t.Fatalf("missing store List = %v, %v; want nil, nil", list, err)
	}
	if n, err := missing.Clear(); err != nil || n != 0 {
		t.Fatalf("missing store Clear = %d, %v; want 0, nil", n, err)
	}

	store := Store{Dir: filepath.Join(t.TempDir(), "recall")}
	type saved struct {
		id   string
		data []byte
	}
	var entries []saved
	for i := 0; i < 3; i++ {
		data := []byte(fmt.Sprintf("entry-%d\n", i) + strings.Repeat("value ", i+1))
		id, err := store.Save(Entry{Command: []string{"echo", fmt.Sprint(i)}, Exit: i}, data)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, saved{id, data})
	}
	list, err := store.List()
	if err != nil || len(list) != len(entries) {
		t.Fatalf("List = %d entries, %v; want %d", len(list), err, len(entries))
	}
	listed := map[string]bool{}
	for _, e := range list {
		listed[e.ID] = true
	}
	for _, e := range entries {
		if !listed[e.id] {
			t.Fatalf("saved entry %s missing from List", e.id)
		}
		_, out, err := store.Load(e.id)
		if err != nil || !bytes.Equal(out, e.data) {
			t.Fatalf("entry %s load: %q, %v", e.id, out, err)
		}
	}
	n, err := store.Clear()
	if err != nil || n != len(entries) {
		t.Fatalf("Clear = %d, %v; want %d", n, err, len(entries))
	}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatalf("List after Clear = %d, %v", len(list), err)
	}
	if n, err := store.Clear(); err != nil || n != 0 {
		t.Fatalf("second Clear = %d, %v", n, err)
	}
	for _, e := range entries {
		if _, _, err := store.Load(e.id); err == nil {
			t.Fatalf("cleared entry %s still loads", e.id)
		}
	}
	for _, id := range []string{
		"", "abc", "00000000000g", strings.Repeat("0", 11), strings.Repeat("0", 13),
		"../00000000000", "00000000000/", "AAAAAAAAAAAA",
	} {
		if _, _, err := store.Load(id); err == nil {
			t.Errorf("Load(%q) succeeded, want an invalid-id error", id)
		}
	}
	big := bytes.Repeat([]byte("x"), MaxBytes+1)
	if _, err := store.Save(Entry{}, big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized Save error = %v, want ErrTooLarge", err)
	}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatalf("oversized Save stored an entry: %d, %v", len(list), err)
	}
	// A body within the limit before redaction can grow past it afterwards;
	// Save must refuse it rather than write an entry Load will reject.
	grown := strings.Repeat("x", MaxBytes-len("password=x")) + "password=x"
	if len(grown) != MaxBytes {
		t.Fatalf("fixture length %d", len(grown))
	}
	if len(redactBody([]byte(grown))) <= MaxBytes {
		t.Skip("redaction no longer grows this fixture")
	}
	if _, err := store.Save(Entry{}, []byte(grown)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("redaction-expanded Save error = %v, want ErrTooLarge", err)
	}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatalf("refused Save stored an entry: %d, %v", len(list), err)
	}
}

// The store tightens a group-readable directory and keeps files private.
func TestStorePermissionsTightened(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits do not apply on Windows")
	}
	dir := filepath.Join(t.TempDir(), "recall")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	store := Store{Dir: dir}
	id, err := store.Save(Entry{Command: []string{"ls"}}, []byte("plain\n"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0700 {
		t.Fatalf("store dir mode = %o, want 700", perm)
	}
	for _, path := range []string{store.dataPath(id), store.jsonPath(id)} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("%s mode = %o, want 600", filepath.Base(path), perm)
		}
	}
}

// Redaction keeps its guarantees through a save/load round trip: the stored
// body is exactly the redacted form, no secret leaks from body or argv, and
// the line structure is preserved.
func TestRoundTripRedactionNotWeakened(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	body := "before\n" +
		"DATABASE_URL=postgres://user:sup3rsecret@db:5432/x\n" +
		"Authorization: Bearer " + sampleBearer + "\n" +
		sampleRSABegin + "\n" +
		"MIIEowIBAAKCAQEA0Z3VS5JJcds3\n" +
		"-----END RSA PRIVATE KEY-----\n" +
		"after\n"
	argv := []string{"deploy", "--token", sampleBearer, "PASSWORD=hunter2hunter2"}
	id, err := store.Save(Entry{Command: argv, Dir: "/work", Exit: 2}, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	e, out, err := store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	want := redactBody([]byte(body))
	if !bytes.Equal(out, want) {
		t.Fatalf("stored body is not the redacted form:\n got %q\nwant %q", out, want)
	}
	for _, leaked := range []string{"sup3rsecret", sampleBearer, "MIIEowIBAAKCAQEA0Z3VS5JJcds3", "hunter2hunter2"} {
		if bytes.Contains(out, []byte(leaked)) {
			t.Fatalf("stored body leaks %q", leaked)
		}
		if strings.Contains(strings.Join(e.Command, " "), leaked) {
			t.Fatalf("stored argv leaks %q: %v", leaked, e.Command)
		}
	}
	if !bytes.Contains(out, []byte("[redacted]")) {
		t.Fatalf("redaction marker missing: %q", out)
	}
	if bytes.Count(out, []byte("\n")) != bytes.Count([]byte(body), []byte("\n")) {
		t.Fatalf("redaction changed the line count: %q", out)
	}
	if e.Original != int64(len(body)) || e.Stored != int64(len(out)) || e.Exit != 2 {
		t.Fatalf("entry fields wrong: %+v", e)
	}
}

func TestScannerMatchesRedaction(t *testing.T) {
	pem := sampleKeyBegin + "\n" +
		strings.Repeat("MIIEowIBAAKCAQEA0Z3VS5JJcds3xfnygWyF8PbnGy0AHB7\n", 800) +
		"-----END PRIVATE KEY-----\n"
	inputs := []string{
		"",
		"plain text\n",
		"API_TOKEN=s3cr3t-value-42\n",
		"postgres://user:secretpw@db:5432/x\n",
		pem,
		strings.Repeat("pad line\n", 4000) + pem,
		"x\xff\x00y\n",
		"Authorization: Bearer sample-token-1234567890\n",
	}
	for i, in := range inputs {
		raw := []byte(in)
		out := redactBody(raw)
		want := !bytes.Equal(out, raw)
		if bytes.Count(out, []byte("\n")) != bytes.Count(raw, []byte("\n")) {
			t.Fatalf("input %d: redaction changed the line count", i)
		}
		for _, size := range []int{1, 7, 1024, len(in) + 1} {
			if size < 1 {
				size = 1
			}
			var s Scanner
			for rest := raw; len(rest) > 0; {
				n := min(size, len(rest))
				s.Write(rest[:n])
				rest = rest[n:]
			}
			s.Write(nil)
			if got := s.Found(); got != want {
				t.Fatalf("input %d chunk %d: Scanner.Found() = %t, want %t", i, size, got, want)
			}
		}
	}
}

// Concurrent saves, loads and listings in one process must not collide or
// corrupt entries; run with -race.
func TestRoundTripConcurrentSavesAndLoads(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	type item struct {
		id   string
		data []byte
	}
	const pre = 12
	items := make([]item, pre)
	for i := range items {
		data := []byte(fmt.Sprintf("pre-entry-%02d\n", i) + strings.Repeat("x", i*17) + "\n")
		id, err := store.Save(Entry{Command: []string{"echo", fmt.Sprint(i)}}, data)
		if err != nil {
			t.Fatal(err)
		}
		items[i] = item{id, data}
	}
	const writers = 16
	ids := make([]string, writers)
	errs := make(chan error, writers*4)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Go(func() {
			data := []byte(fmt.Sprintf("writer-%02d\n", i) + strings.Repeat("y", i*31) + "\n")
			id, err := store.Save(Entry{Command: []string{"echo", "writer"}}, data)
			if err != nil {
				errs <- err
				return
			}
			ids[i] = id
		})
	}
	for r := 0; r < 4; r++ {
		wg.Go(func() {
			for n := 0; n < 10; n++ {
				for i, it := range items {
					_, out, err := store.Load(it.id)
					if err != nil {
						errs <- fmt.Errorf("load %d: %w", i, err)
						return
					}
					if !bytes.Equal(out, it.data) {
						errs <- fmt.Errorf("entry %d corrupted", i)
						return
					}
				}
			}
		})
	}
	for l := 0; l < 2; l++ {
		wg.Go(func() {
			for n := 0; n < 10; n++ {
				list, err := store.List()
				if err != nil {
					errs <- err
					return
				}
				seen := map[string]bool{}
				for _, e := range list {
					if !validID(e.ID) || seen[e.ID] {
						errs <- fmt.Errorf("bad listing entry %q", e.ID)
						return
					}
					seen[e.ID] = true
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	seen := map[string]bool{}
	for i, id := range ids {
		if id == "" || !validID(id) || seen[id] {
			t.Errorf("writer %d id = %q", i, id)
			continue
		}
		seen[id] = true
		_, out, err := store.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		want := []byte(fmt.Sprintf("writer-%02d\n", i) + strings.Repeat("y", i*31) + "\n")
		if !bytes.Equal(out, want) {
			t.Errorf("writer %d content mismatch: %q", i, out)
		}
	}
}

func FuzzRecallScannerRedact(f *testing.F) {
	seeds := [][]byte{
		[]byte(""),
		[]byte("plain line\n"),
		[]byte("API_TOKEN=s3cr3t-value-42\n"),
		[]byte("postgres://user:secretpw@db:5432/x\n"),
		[]byte(sampleKeyBegin + "\nMIIEowIBAAKCAQEA0Z3VS5JJcds3\n-----END PRIVATE KEY-----\n"),
		[]byte("a\x00\xff\xfe\r\nb\rc\n"),
		[]byte("Authorization: Bearer " + sampleBearer + "\n"),
	}
	for _, s := range seeds {
		f.Add(s, 0)
		f.Add(s, 1)
		f.Add(s, 4096)
	}
	f.Fuzz(func(t *testing.T, data []byte, split int) {
		out := redactBody(data)
		if bytes.Count(out, []byte("\n")) != bytes.Count(data, []byte("\n")) {
			t.Fatalf("redaction changed line count: %d -> %d", bytes.Count(data, []byte("\n")), bytes.Count(out, []byte("\n")))
		}
		want := !bytes.Equal(out, data)
		k := 0
		if n := len(data); n > 1 {
			k = (split % n)
			if k < 0 {
				k += n
			}
		}
		var chunked Scanner
		chunked.Write(data[:k])
		chunked.Write(data[k:])
		if got := chunked.Found(); got != want {
			t.Fatalf("chunked Scanner.Found() = %t, want %t (len %d split %d)", got, want, len(data), k)
		}
		var whole Scanner
		whole.Write(data)
		if got := whole.Found(); got != want {
			t.Fatalf("whole Scanner.Found() = %t, want %t (len %d)", got, want, len(data))
		}
	})
}
