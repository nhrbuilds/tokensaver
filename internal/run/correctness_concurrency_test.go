package run

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Concurrent Command runs share a recall store without racing or colliding;
// run with -race.
func TestCorrectnessConcurrentCommands(t *testing.T) {
	needShell(t)
	base, _, _ := testOptions(t)
	const n = 12
	ids := make([]string, n)
	outs := make([]*bytes.Buffer, n)
	summaries := make([]Summary, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Go(func() {
			var out bytes.Buffer
			o := base
			o.Stdout = &out
			o.Stderr = new(bytes.Buffer)
			script := fmt.Sprintf("echo run-%02d; seq 1 300", i)
			<-start
			s, err := Command(context.Background(), []string{shell, "-c", script}, o)
			if err != nil {
				t.Errorf("run %d: %v", i, err)
				return
			}
			if s.Exit != 0 || s.Failed {
				t.Errorf("run %d: %+v", i, s)
				return
			}
			ids[i] = s.ID
			outs[i] = &out
			summaries[i] = s
		})
	}
	close(start)
	wg.Wait()
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		id := ids[i]
		if id == "" || seen[id] {
			t.Errorf("run %d id = %q", i, id)
			continue
		}
		seen[id] = true
		s := summaries[i]
		if !s.Stored || s.Returned >= s.Original {
			t.Errorf("run %d summary %+v", i, s)
		}
		if outs[i] == nil || int64(outs[i].Len()) != s.Returned {
			t.Errorf("run %d wrote %d bytes, summary says %d", i, outs[i].Len(), s.Returned)
		}
		_, raw, err := base.Store.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		var want strings.Builder
		fmt.Fprintf(&want, "run-%02d\n", i)
		for j := 1; j <= 300; j++ {
			fmt.Fprintf(&want, "%d\n", j)
		}
		if string(raw) != want.String() {
			t.Errorf("run %d stored output mismatch: got %d bytes want %d", i, len(raw), want.Len())
		}
	}
}
