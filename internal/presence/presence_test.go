package presence

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestRecognizedProducts(t *testing.T) {
	for raw, want := range map[string]string{"claude-cli/1.2.3 (sdk)": "Claude Code", "Claude Desktop/2.0": "Claude Desktop", "codex_cli_rs/2": "Codex", "VS Code": "VS Code", "mycodex/private": "", "/private/Claude": "", "alice@example.test": ""} {
		if got := Label(raw); got != want || Label(got) != want {
			t.Errorf("%q mapped to %q", raw, got)
		}
	}
	c := New()
	c.AddMCP("claude-code")
	c.AddMCP("Claude Code")
	c.AddProxy("claude-cli/1")
	c.AddProxy("codex")
	c.AddProxy("unknown-user")
	var tracker Tracker
	s := tracker.Update(c)
	if s.Agents != 2 || s.MCPAgents != 1 || s.ProxyAgents != 2 || s.Sessions != 2 || s.Connections != 3 || s.Unknown != 1 {
		t.Fatal(s)
	}
	tracker.Update(New())
	for _, name := range []string{"kiro", "cursor", "zed", "kiro"} {
		c = New()
		c.AddMCP(name)
		s = tracker.Update(c)
	}
	if !slices.Equal(s.Recent, []string{"Kiro", "Zed", "Cursor"}) {
		t.Fatal(s)
	}
}
func TestLocalExpiryAndCleanup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	c := New()
	c.AddMCP("codex")
	c.AddProxy("unknown")
	stop := Publish(func() Counts { return c })
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := New()
		got.IncludeLocal(time.Now())
		if got.MCP["Codex"] == 1 && got.Proxy[""] == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := New()
	got.IncludeLocal(time.Now().Add(2 * ttl))
	if len(got.MCP)+len(got.Proxy) != 0 {
		t.Fatal(got)
	}
	stop()
	stop = nil
	files, err := os.ReadDir(filepath.Join(home, ".tokensaver", "live"))
	if err != nil || len(files) > 0 {
		t.Fatal(files, err)
	}
}

func TestConnectedSinceFollowsRuns(t *testing.T) {
	var tr Tracker
	base := time.Date(2030, 3, 4, 5, 6, 7, 0, time.UTC)
	at := func(sec int, mcp, proxy map[string]int) Summary {
		c := New()
		for k, n := range mcp {
			c.MCP[k] = n
		}
		for k, n := range proxy {
			c.Proxy[k] = n
		}
		return tr.UpdateAt(c, base.Add(time.Duration(sec)*time.Second))
	}
	since := func(s Summary, label string) (time.Time, bool) {
		for _, a := range s.Details {
			if a.Label == label {
				return a.Since, true
			}
		}
		return time.Time{}, false
	}
	at(0, map[string]int{"Codex": 1}, nil)
	// Moving from MCP to proxy keeps the run.
	s := at(5, nil, map[string]int{"Codex": 2, "": 1})
	if got, ok := since(s, "Codex"); !ok || !got.Equal(base) {
		t.Fatalf("since = %v %v", got, ok)
	}
	if len(s.Details) != 1 || s.Details[0].Proxy != 2 || s.Unknown != 1 {
		t.Fatalf("details = %+v", s)
	}
	if _, ok := since(at(9, nil, nil), "Codex"); ok {
		t.Fatal("absent agent kept a start time")
	}
	s = at(12, map[string]int{"Codex": 1, "Kiro": 1}, nil)
	if got, _ := since(s, "Codex"); !got.Equal(base.Add(12 * time.Second)) {
		t.Fatalf("re-arrival since = %v", got)
	}
	if s.Details[0].Label != "Codex" || s.Details[1].Label != "Kiro" {
		t.Fatalf("details not sorted: %+v", s.Details)
	}
}

func TestCountsEqualAndClone(t *testing.T) {
	a := New()
	a.AddMCP("codex")
	a.AddProxy("unknown")
	b := a.Clone()
	if !a.Equal(b) {
		t.Fatal("clone differs")
	}
	b.AddProxy("kiro")
	if a.Equal(b) || a.Proxy["Kiro"] != 0 {
		t.Fatal("clone shares maps or Equal missed a change")
	}
	if !New().Equal(Counts{}) {
		t.Fatal("empty and nil counts differ")
	}
}

// The tray skips UpdateAt for unchanged counts, which is only safe while a
// repeated update returns the same summary at any later time.
func TestUnchangedCountsKeepSummary(t *testing.T) {
	var tr Tracker
	base := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	c := New()
	c.AddMCP("codex")
	c.AddProxy("kiro")
	c.AddProxy("")
	first := tr.UpdateAt(c, base)
	again := tr.UpdateAt(c.Clone(), base.Add(time.Minute))
	if !reflect.DeepEqual(first, again) {
		t.Fatalf("summary changed:\n%+v\n%+v", first, again)
	}
}

func TestIncludeLocalIgnoresOtherFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := directory(true)
	if dir == "" {
		t.Fatal("no live directory")
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte(`{"MCP":{"Codex":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := New()
	got.IncludeLocal(time.Now())
	if len(got.MCP)+len(got.Proxy) != 0 {
		t.Fatal(got)
	}
}

func TestMiniMaxCodeLabels(t *testing.T) {
	for _, raw := range []string{"mcode", "minimax-code/0.8.1", "MiniMax Code", "MiniMax Code/1"} {
		if got := Label(raw); got != "MiniMax Code" {
			t.Errorf("Label(%q)=%q", raw, got)
		}
	}
	if Label("MiniMax") != "" {
		t.Error("provider name alone does not identify the client")
	}
}
