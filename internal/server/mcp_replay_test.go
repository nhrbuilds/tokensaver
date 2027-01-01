package server

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// -capture-replay writes the current server's replies into the corpus. It was
// used to record the behaviour before the repair step was added.
var captureReplay = flag.Bool("capture-replay", false, "record replay expectations")

const replayFile = "testdata/mcp-replay.json"

type replayReply struct {
	Text  string `json:"text"`
	Error bool   `json:"error,omitempty"`
	Kind  string `json:"kind,omitempty"`
}

type replayCase struct {
	Name      string                 `json:"name"`
	Label     string                 `json:"label"`
	Profiles  []string               `json:"profiles,omitempty"`
	Call      map[string]any         `json:"call"`
	Canonical map[string]any         `json:"canonical,omitempty"`
	Want      map[string]replayReply `json:"want,omitempty"`
}

type replayCorpus struct {
	Note  string       `json:"note"`
	Cases []replayCase `json:"cases"`
}

func loadReplay(t *testing.T) replayCorpus {
	t.Helper()
	data, err := os.ReadFile(replayFile)
	if err != nil {
		t.Fatal(err)
	}
	var corpus replayCorpus
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	return corpus
}

// replayServer returns a function that runs one call on a new session, so no
// reply carries a repeat note, and reports the recorded failure category.
func replayServer(t *testing.T, profile string) func(map[string]any) replayReply {
	t.Helper()
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"app.go":     "package app\n\n// Limit caps Total.\nconst Limit = 10\n\n// Total adds.\nfunc Total(a, b int) int { return min(a+b, Limit) }\n",
		"data.json":  "{\"limits\":{\"max\":10}}\n",
		"secret.txt": "password=sample-value-for-unit-test\n",
	})
	c := Config{Root: root, InspectTools: true, Focus: profile == "focus",
		Store: cache.Store{Dir: filepath.Join(t.TempDir(), "cache")}, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	return func(args map[string]any) replayReply {
		t.Helper()
		before := len(kinds(t, root))
		text, failed := reviewClient(t, c)(args)
		reply := replayReply{Text: strings.ReplaceAll(text, root, "$ROOT"), Error: failed}
		if after := kinds(t, root); len(after) > before {
			_, reply.Kind, _ = strings.Cut(after[len(after)-1], ":")
		}
		return reply
	}
}

func replayProfiles(c replayCase) []string {
	if len(c.Profiles) > 0 {
		return c.Profiles
	}
	return []string{"inspect", "focus"}
}

// Validates: Requirements 2.1
func TestReplayVariantsRunAsCanonical(t *testing.T) {
	corpus := loadReplay(t)
	for _, profile := range []string{"inspect", "focus"} {
		t.Run(profile, func(t *testing.T) {
			call := replayServer(t, profile)
			for _, c := range corpus.Cases {
				if c.Label != "repair" || !slices.Contains(replayProfiles(c), profile) {
					continue
				}
				want, got := call(c.Canonical), call(c.Call)
				if want.Error && profile == "inspect" && !strings.HasPrefix(c.Name, "refused-") {
					t.Errorf("%s: canonical call fails: %s", c.Name, want.Text)
				}
				if got != want {
					t.Errorf("%s: got %+v\nwant %+v", c.Name, got, want)
				}
			}
		})
	}
}

// Validates: Requirements 3.1, 3.2, 3.3, 3.4
func TestReplayPreservesCanonicalAndRefusedCalls(t *testing.T) {
	corpus := loadReplay(t)
	for _, profile := range []string{"inspect", "focus"} {
		call := replayServer(t, profile)
		for i := range corpus.Cases {
			c := &corpus.Cases[i]
			args := c.Call
			if c.Label == "repair" {
				args = c.Canonical
			}
			if !slices.Contains(replayProfiles(*c), profile) {
				continue
			}
			got := call(args)
			if *captureReplay {
				if c.Want == nil {
					c.Want = map[string]replayReply{}
				}
				c.Want[profile] = got
				continue
			}
			want := c.Want[profile]
			if want.Error {
				// Refusal wording and replacement calls are covered by
				// recovery_call_test.go. Here the call stays refused with
				// its category, and ambiguity gets no replacement.
				offered := strings.Contains(got.Text, `{"op":`)
				if strings.HasPrefix(c.Name, "keep-conflict") && offered {
					t.Errorf("%s/%s: replacement for a conflict: %q", profile, c.Name, got.Text)
				}
				got.Text, want.Text = "", ""
			}
			if got != want {
				t.Errorf("%s/%s: got %+v\nwant %+v", profile, c.Name, got, c.Want[profile])
			}
		}
	}
	if !*captureReplay {
		return
	}
	var b strings.Builder
	note, _ := json.Marshal(corpus.Note)
	b.WriteString("{\n \"note\": " + string(note) + ",\n \"cases\": [\n")
	for i, c := range corpus.Cases {
		line, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("  " + string(line))
	}
	b.WriteString("\n ]\n}\n")
	if err := os.WriteFile(replayFile, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

// Analytics labels a repaired call by the op it runs, and keys repeats on the
// repaired arguments.
func TestRepairRunsBeforeMeasurement(t *testing.T) {
	analyticsHome(t)
	c := Config{Root: t.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	writeFiles(t, c.Root, map[string]string{"a.txt": "one\n"})
	call := reviewClient(t, c)
	call(map[string]any{"file": "a.txt"})
	call(map[string]any{"op": "read", "path": "a.txt"})
	if got := kinds(t, c.Root); !slices.Equal(got, []string{"condensed_read:", "condensed_read:"}) {
		t.Fatal(got)
	}
}
