package analyze

import (
	"bytes"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// FuzzReducerMutation is a differential fuzzer over every registered reducer:
// arbitrary input must not panic or destabilize, and a fresh diagnostic
// appended to the input must appear in the view, cause refusal, or be caught
// by the guard. A silent loss fails.
func FuzzReducerMutation(f *testing.F) {
	f.Add([]byte("f.c:1:2: error: missing\nf.c:2:2: error: missing\n"))
	f.Add([]byte("{\"Action\":\"run\",\"Package\":\"p\",\"Test\":\"T\"}\n{\"Action\":\"fail\",\"Package\":\"p\",\"Test\":\"T\"}\n"))
	f.Add([]byte("\n/w/a.js\n  1:1  error  boom  rule\n\n✖ 1 problem (1 error, 0 warnings)\n"))
	f.Add([]byte("m.py:1:2: error: bad type  [return-value]\nFound 1 error in 1 file\n"))
	f.Add([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\n"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) == 0 || len(raw) > 1<<16 {
			return
		}
		const sentinel = "error: ts-reducer-fuzz-mutation-4e8a"
		if bytes.Contains(raw, []byte(sentinel)) {
			return
		}
		mutated := append(append([]byte(nil), raw...), []byte("\n"+sentinel+"\n")...)
		for _, name := range ReducerNames() {
			res, panicked := propCall(name, raw)
			if panicked != nil {
				t.Fatalf("%s panicked on %q: %v", name, raw, panicked)
			}
			res2, panicked := propCall(name, raw)
			if panicked != nil || res != res2 {
				t.Fatalf("%s unstable or panicked on second call", name)
			}
			if len(res.Text) > len(raw)+1024 {
				t.Fatalf("%s grew from %d to %d bytes", name, len(raw), len(res.Text))
			}
			mres, panicked := propCall(name, mutated)
			if panicked != nil {
				t.Fatalf("%s panicked on mutated input: %v", name, panicked)
			}
			if mres.Text == "" || propFaithful(mres) {
				continue // refusal or faithful reconstruction
			}
			if strings.Contains(mres.Text, sentinel) {
				continue // mutated detail preserved
			}
			if guard.Hides(mutated, []byte(mres.Text)) {
				continue // validation catches the loss
			}
			t.Fatalf("%s silently dropped the appended diagnostic:\nraw=%q\nmutated=%q\ntext=%q", name, raw, mutated, mres.Text)
		}
	})
}
