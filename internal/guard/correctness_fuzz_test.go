package guard

import (
	"bytes"
	"testing"
)

// FuzzGuard asserts the guard's core invariants on arbitrary bytes: identity
// never hides, results are deterministic, and adding or mutating a fresh
// diagnostic in a valid pair is detected.
func FuzzGuard(f *testing.F) {
	f.Add([]byte(""), []byte(""))
	f.Add([]byte("error: A\nerror: B\n"), []byte("error: A\nerror: B"))
	f.Add([]byte("--- FAIL: TestX (0.00s)\n"), []byte("Go test: 1 failed\n  [FAIL] TestX"))
	f.Add([]byte("all good\n"), []byte("all good"))
	f.Add([]byte(PathsHeader+"a/b\n"), []byte(PathsHeader+"a/ b"))
	f.Add([]byte("x.c:1:2: error: missing\nx.c:3:2: error: missing\n"), []byte("x.c:1-3: error: missing  (×2) [col 2] [step 2]"))
	f.Fuzz(func(t *testing.T, raw, text []byte) {
		if len(raw) > 1<<16 || len(text) > 1<<16 {
			return
		}
		if Hides(raw, raw) {
			t.Fatalf("Hides(raw, raw) = true for %q", raw)
		}
		first, second := Hides(raw, text), Hides(raw, text)
		if first != second {
			t.Fatalf("Hides is unstable")
		}
		if Hides(raw, text) {
			return // not a valid pair; mutation detection applies to valid ones
		}
		const sentinel = "error: ts-guard-fuzz-mutation-7c1d"
		if bytes.Contains(raw, []byte(sentinel)) || bytes.Contains(text, []byte(sentinel)) {
			return
		}
		mutated := append(append([]byte(nil), raw...), []byte("\n"+sentinel+"\n")...)
		if !Hides(mutated, text) {
			t.Fatalf("mutated diagnostic not detected:\nraw=%q\ntext=%q", raw, text)
		}
	})
}
