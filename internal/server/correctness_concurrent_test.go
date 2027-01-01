package server

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestCorrectnessConcurrentMixedRequests(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	files := map[string]string{
		"a.txt":    "alpha\nneedle one\nomega\n",
		"b.txt":    "beta\nneedle two\nomega\n",
		"cold.txt": "cold cache line\nneedle cold\n",
	}
	writeFiles(t, root, files)
	c := Config{
		Root:         root,
		InspectTools: true,
		Timeout:      5 * time.Second,
		Store:        cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute},
		Limits:       condense.Limits{Chars: 8000, Lines: 200},
	}
	cl := correctnessSession(t, c)
	expected := func(args map[string]any) string {
		t.Helper()
		text, failed, err := correctnessCall(t.Context(), cl, args)
		if err != nil || failed {
			t.Fatalf("sequential %v: %q %v %v", args, text, failed, err)
		}
		return text
	}
	selectA := expected(map[string]any{"op": "select", "path": "a.txt", "match": "needle"})
	selectB := expected(map[string]any{"op": "select", "path": "b.txt", "match": "needle"})
	type request struct {
		name   string
		args   map[string]any
		want   string
		failed bool
	}
	requests := []request{
		{"read a", map[string]any{"op": "read", "path": "a.txt"}, files["a.txt"], false},
		{"read b", map[string]any{"op": "read", "path": "b.txt"}, files["b.txt"], false},
		{"read a match", map[string]any{"op": "read", "path": "a.txt", "match": "needle"}, "2: needle one", false},
		{"read cached", map[string]any{"op": "read", "path": "a.txt", "cache": true}, files["a.txt"], false},
		{"read cold cached", map[string]any{"op": "read", "path": "cold.txt", "cache": true}, files["cold.txt"], false},
		{"select a", map[string]any{"op": "select", "path": "a.txt", "match": "needle"}, selectA, false},
		{"select b", map[string]any{"op": "select", "path": "b.txt", "match": "needle"}, selectB, false},
		{"missing", map[string]any{"op": "read", "path": "missing.txt"}, "", true},
	}
	const workers, rounds = 12, 15
	var wg sync.WaitGroup
	errs := make(chan string, workers*rounds)
	ctx := t.Context()
	for w := range workers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for r := range rounds {
				if (w+r)%5 == 0 {
					text, failed, err := correctnessCall(ctx, cl, map[string]any{"op": "analytics"})
					if err != nil || failed || !strings.Contains(text, "Scope current project") {
						errs <- fmt.Sprintf("analytics: %q %v %v", text, failed, err)
					}
					continue
				}
				req := requests[(w*7+r)%len(requests)]
				text, failed, err := correctnessCall(ctx, cl, req.args)
				if err != nil {
					errs <- fmt.Sprintf("%s: protocol error %v", req.name, err)
					continue
				}
				if failed != req.failed {
					errs <- fmt.Sprintf("%s: failed=%v, want %v: %q", req.name, failed, req.failed, text)
					continue
				}
				if req.failed {
					if !strings.Contains(text, "missing.txt") {
						errs <- fmt.Sprintf("%s: refusal %q does not name the path", req.name, text)
					}
					continue
				}
				if text != req.want {
					errs <- fmt.Sprintf("%s: got %q, want %q", req.name, text, req.want)
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
	// The same requests after the burst still give the sequential answers.
	for _, req := range requests {
		if req.failed {
			continue
		}
		text, failed, err := correctnessCall(ctx, cl, req.args)
		if err != nil || failed || text != req.want {
			t.Errorf("after burst %s: %q %v %v", req.name, text, failed, err)
		}
	}
}
