// Command replay feeds captures through the shipping renderer, without
// executing the recorded command. JSON input and output are one case per line.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"time"

	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
	"tokensaver/internal/run"
)

type capture struct {
	Pack      bool
	Templates bool
	Argv      []string
	Exit      int
	Raw       string
}

func main() {
	if err := replay(); err != nil {
		log.Fatal(err)
	}
}

func replay() error {
	dir, err := os.MkdirTemp("", "tokensaver-replay-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	input, output := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	registry := filters.BuiltinRegistry()
	for {
		var c capture
		if err := input.Decode(&c); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		var b bytes.Buffer
		o := run.Options{Pack: c.Pack, Templates: c.Templates, Registry: registry, Stdout: &b, Store: recall.Store{Dir: dir}, Limits: condense.Limits{Chars: 8000, Lines: 200}}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		s, err := o.Replay(c.Argv, []byte(c.Raw), c.Exit)
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		if err != nil {
			return err
		}
		if !s.Comparable || s.Returned != int64(b.Len()) || s.Exit != c.Exit {
			return fmt.Errorf("invalid replay: %v", c.Argv)
		}
		var recalled string
		if s.Stored {
			entry, data, err := o.Store.Load(s.ID)
			if err != nil || entry.Exit != c.Exit {
				return fmt.Errorf("invalid recall for %v: %v", c.Argv, err)
			}
			recalled = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		if err := output.Encode(map[string]any{
			"result": b.String(), "original": s.Original, "filter": s.Filter,
			"guarded": s.Guarded, "id": s.ID, "recalled": recalled,
			"us": elapsed.Microseconds(), "allocated": after.TotalAlloc - before.TotalAlloc,
		}); err != nil {
			return err
		}
	}
}
