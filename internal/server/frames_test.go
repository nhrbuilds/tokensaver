package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
)

func putBriefFile(t *testing.T, c Config, path, body string) {
	t.Helper()
	path = filepath.Join(c.Root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLogLocationFormats(t *testing.T) {
	c := autoFixture(t)
	var log strings.Builder
	for i, item := range []struct{ file, format string }{
		{"src/file.go", "%s:2:7: bad type"},
		{"src/run.py", "  File \"%s\", line 2, in main"},
		{"pages/app.vue", "  at createView (%s:2:7)"},
		{"service/server.ts", "%s(2,25): error TS1203"},
		{"app/Order.cs", "at Order() in %s:line 2"},
		{"app/Service.php", "thrown in %s on line 2"},
		{"src/lib.rs", "  --> %s:2:1"},
		{"test/run.sh", "%s: line 2: unknown"},
		{"tools/init.rb", "%s:2:in main"},
		{"src/app.kt", "  at pkg.Run(%s:2)"},
		{"lib/app.dart", "at main (%s:2:6)"},
	} {
		putBriefFile(t, c, item.file, fmt.Sprintf("\n// marker_%02d\n", i))
		fmt.Fprintf(&log, item.format+"\n", item.file)
	}
	putBriefFile(t, c, "compile.err", log.String())
	req := CondenseInput{Op: "brief", Task: "Explain compile.err"}
	r, _, err := c.condense(t.Context(), req)
	if err != nil || strings.Contains(fmt.Sprint(r.Content[0]), "marker_") {
		t.Fatal("unexpected follow", err)
	}
	req.Source = true
	r, _, err = c.condense(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(r.Content[0])
	if strings.Count(got, "marker_") != 11 || strings.Contains(got, req.Task) {
		t.Fatal(got)
	}
}

func TestFollowFrames(t *testing.T) {
	c := autoFixture(t)
	c.FollowLocations = true
	body := "package main\nfunc diagnose() {\n" + strings.Repeat("  println(42)\n", 18) + "  println(99)\n}\n" + strings.Repeat("// unneeded\n", 70)
	putBriefFile(t, c, "lib/worker.go", body)
	log := "WARN check retry\nlib/worker.go:10:2: error: a\n  lib/worker.go:11:2: error: b\nlib/worker.go:10:2\n"
	putBriefFile(t, c, "failure.log", log)
	e := new(analytics.Event)
	got, err := c.AgentBriefs(analytics.WithEvent(t.Context(), e), []string{"Read failure.log", "Explain failure.log"}, "codex")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"For 1, 2", "WARN check retry", "error: a", "error: b", "2: func diagnose()", "21:   println(99)", "22: }"} {
		if !strings.Contains(got, value) {
			t.Errorf("missing %q in %s", value, got)
		}
	}
	if strings.Contains(got, "unneeded") || strings.Count(got, "println(42)") != 18 || e.SavedCalls != 1 || e.Original != int64(len(body)+len(log)) {
		t.Fatal(got, e)
	}
	c.Limits.Lines = 10
	if got, err := c.AutoBrief(t.Context(), "failure.log", false); got != "" || !errors.Is(err, errBriefBudget) {
		t.Fatal(got, err)
	}
}

func TestFollowScope(t *testing.T) {
	c := autoFixture(t)
	c.FollowLocations = true
	putBriefFile(t, c, ".hidden/file.go", "secret\n")
	putBriefFile(t, c, "data.txt", "secret\n")
	putBriefFile(t, c, "safe.go", "// src/other.go:1\n")
	putBriefFile(t, c, "src/other.go", "secret\n")
	putBriefFile(t, c, "outside.go", "secret\n")
	other := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(other, []byte("secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(other, filepath.Join(c.Root, "link.go"))
	refs := []string{".hidden/file.go:1", "data.txt:1", "../outside.go:1", "link.go:1", filepath.ToSlash(other) + ":1", "src/no.go:1", "https://example.org/outside.go:1", "safe.go:1"}
	putBriefFile(t, c, "frames.out", strings.Join(refs, "\n"))
	got, err := c.AutoBrief(t.Context(), "Inspect frames.out", false)
	if err != nil || strings.Contains(got, "secret") || !strings.Contains(got, "src/other.go:1") {
		t.Fatal(got, err)
	}
	putBriefFile(t, c, "stale.log", "safe.go:200\n")
	putBriefFile(t, c, "private.go", "// password=sample-value-for-unit-test\n")
	putBriefFile(t, c, "sensitive.log", "private.go:1\n")
	for _, task := range []string{"safe.go", "stale.log", "sensitive.log", "frames.out:1"} {
		if got, err := c.AutoBrief(t.Context(), task, true); got != "" || err == nil {
			t.Fatalf("partial result for %s: %s %v", task, got, err)
		}
	}
}

func TestJSONRange(t *testing.T) {
	c := autoFixture(t)
	for i := 8; i <= 12; i++ {
		putBriefFile(t, c, fmt.Sprintf("data/site%02d.json", i), fmt.Sprintf("{\"queue_name\":\"shop%d\",\"other\":1234}", i))
	}
	got, err := c.AutoBrief(t.Context(), "Audit data/site08.json through data/site12.json for top-level queue_name.", false)
	if err != nil || strings.Count(got, "shop") != 5 || strings.Contains(got, "1234") {
		t.Fatal(got, err)
	}
	for _, task := range []string{
		"data/site08.json through data/site13.json", "data/site08.json through data/site9.json",
		"data/site12.json through data/site08.json", "data/site08.json through data/site33.json",
		"data/site08.json through other/site12.json",
	} {
		if got, err := c.AutoBrief(t.Context(), task, false); got != "" || err == nil {
			t.Errorf("partial range: %q %v", got, err)
		}
	}
	putBriefFile(t, c, "data/site10.json", "{\"other\":0}")
	if got, err := c.AutoBrief(t.Context(), "Audit data/site08.json through data/site12.json for top-level queue_name.", false); got != "" || err == nil {
		t.Fatal(got, err)
	}
}

func TestFollowExplicitSource(t *testing.T) {
	c := autoFixture(t)
	c.FollowLocations = true
	body := "package main\nfunc firstAction() {}\n" + strings.Repeat("// gap with ordinary content\n", 30) + "func lastAction() {}\n"
	putBriefFile(t, c, "worker.go", body)
	putBriefFile(t, c, "test.log", "worker.go:33: failure\n")
	for _, task := range []string{"Explain firstAction in worker.go using test.log", "Read worker.go:2 and test.log"} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || strings.Count(got, "func firstAction") != 1 || strings.Count(got, "func lastAction") != 1 {
			t.Fatalf("%q: %s %v", task, got, err)
		}
	}
	putBriefFile(t, c, "empty.log", "unknown.go:2\n")
	if got, err := c.AutoBrief(t.Context(), "empty.log", false); err != nil || !strings.Contains(got, "No matching local") {
		t.Fatal(got, err)
	}
	if filepath.VolumeName(c.Root) == "" {
		putBriefFile(t, c, "local.log", filepath.Join(c.Root, "worker.go")+":33: failure\n")
		if got, err := c.AutoBrief(t.Context(), "local.log", false); err != nil || !strings.Contains(got, "func lastAction") {
			t.Fatal(got, err)
		}
	}
}

func TestFollowLimits(t *testing.T) {
	c := autoFixture(t)
	c.FollowLocations = true
	putBriefFile(t, c, "worker.go", strings.Repeat("// note\n", 65))
	var frames, files strings.Builder
	for i := 1; i <= 65; i++ {
		fmt.Fprintf(&frames, "worker.go:%d\n", i)
	}
	for i := range maxBatch {
		putBriefFile(t, c, fmt.Sprintf("worker%d.go", i), "// note\n")
		fmt.Fprintf(&files, "worker%d.go:1\n", i)
	}
	for _, log := range []string{frames.String(), files.String(), strings.Repeat("worker.go:1\n", 1025)} {
		putBriefFile(t, c, "test.log", log)
		if got, err := c.AutoBrief(t.Context(), "test.log", false); got != "" || err == nil {
			t.Errorf("accepted oversized input: %.120q %v", got, err)
		}
	}
}

func TestJSONFields(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "site.json", `{"queue_name":"alpha","worker_id":"beta","debug":true}`)
	for _, task := range []string{
		"Show top-level queue_name and worker_id in site.json",
		"Show top-level queue_name and debug in site.json",
		"Review the whole file site.json and top-level queue_name",
	} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || !strings.Contains(got, "alpha") || !strings.Contains(got, "beta") || !strings.Contains(got, "debug") {
			t.Fatal(got, err)
		}
	}
}
