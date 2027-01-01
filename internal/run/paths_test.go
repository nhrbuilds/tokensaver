package run

import (
	"bytes"
	"strings"
	"testing"

	"tokensaver/internal/guard"
	"tokensaver/internal/recall"
)

func TestPathListingReplay(t *testing.T) {
	source := strings.Repeat("app/engine/declarations/error.go\napp/engine/declarations/data.go\n", 60)
	for _, cmd := range [][]string{{"git", "ls-files"}, {"rg", "--files"}, {"find", "."}, {"fd", "."}} {
		o, out, _ := testOptions(t)
		if cmd[0] == "git" || cmd[0] == "rg" {
			if s, err := o.Replay(cmd, []byte(source), 0); err != nil || s.Stored || out.String() != source {
				t.Fatal("unexpected default grouping", cmd, err)
			}
			out.Reset()
		}
		o.GroupPaths = true
		s, err := o.Replay(cmd, []byte(source), 0)
		body, id, ok := strings.Cut(out.String(), "\n… 120 paths: tokensaver recall ")
		if err != nil || !s.Stored || len(body) >= len(source) || !ok || id != s.ID+"\n" || !guard.SamePaths([]byte(source), []byte(body)) {
			t.Fatal(cmd, s, err, out)
		}
		if _, data, err := o.Store.Load(s.ID); err != nil || !bytes.Equal(data, []byte(source)) {
			t.Fatal(err, len(data))
		}
		out.Reset()
		o.Store = recall.Store{}
		if _, err = o.Replay(cmd, []byte(source), 0); err != nil || out.String() != source {
			t.Fatal("no store", cmd, err)
		}
	}
	for _, raw := range []string{source + "trailing space \n", source + "rg: missing path\n", source + "embedded\x00data\n", source + "unfinished"} {
		o, out, _ := testOptions(t)
		o.GroupPaths = true
		if _, err := o.Replay([]string{"rg", "--files"}, []byte(raw), 1); err != nil || out.String() != raw {
			t.Fatal(err, out)
		}
	}
}
